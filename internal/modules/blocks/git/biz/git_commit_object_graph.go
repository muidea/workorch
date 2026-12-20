package git

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	gitevents "github.com/muidea/workorch/internal/modules/blocks/git/pkg/events"
)

const (
	gitSnapshotMaxObjects     = gitevents.RuntimeCommitSnapshotMaxObjects
	gitSnapshotMaxBytes       = gitevents.RuntimeCommitSnapshotMaxBytes
	gitSnapshotMaxObjectBytes = gitevents.RuntimeCommitSnapshotMaxObjectBytes
	gitSnapshotMaxDepth       = gitevents.RuntimeCommitSnapshotMaxDepth
	gitSnapshotMaxStatusBytes = 256 * 1024
)

// Body 保留完整 binary object bytes；不能使用 JSON string 保存 tree/blob，
// 因为无效 UTF-8 会被 JSON encoder 替换。此 DTO 仅属于 Git owner。
type gitSnapshotObject struct {
	Kind string
	ID   string
	Body []byte
}

type gitSnapshotTreeMember struct {
	Kind string
	ID   string
	Name string // Raw filename bytes; never normalized or interpreted as argv.
	Mode string
}

// parseGitSnapshotTree consumes the raw Git tree grammar, not ls-tree's
// display rendering. It never interprets filenames as refs, argv or paths.
func parseGitSnapshotTree(body []byte, objectIDBytes int) ([]gitSnapshotTreeMember, error) {
	if objectIDBytes != 20 && objectIDBytes != 32 {
		return nil, fmt.Errorf("Git snapshot tree requires a supported object format")
	}
	members := []gitSnapshotTreeMember{}
	names := map[string]bool{}
	for len(body) > 0 {
		space := bytes.IndexByte(body, ' ')
		if space < 1 {
			return nil, fmt.Errorf("Git snapshot tree has an invalid mode field")
		}
		mode := string(body[:space])
		body = body[space+1:]
		zero := bytes.IndexByte(body, 0)
		if zero < 1 || len(body)-zero-1 < objectIDBytes {
			return nil, fmt.Errorf("Git snapshot tree has an incomplete member")
		}
		name := string(body[:zero])
		if name == "." || name == ".." || strings.Contains(name, "/") || names[name] {
			return nil, fmt.Errorf("Git snapshot tree has an invalid or duplicated name")
		}
		names[name] = true
		kind := "blob"
		switch mode {
		case "40000":
			kind = "tree"
		case "100644", "100755", "120000":
		case "160000":
			// A gitlink names another repository, not a local blob. Never
			// claim the submodule's bytes have been retained or validated.
			return nil, fmt.Errorf("Git snapshot cannot prove submodule contents")
		default:
			return nil, fmt.Errorf("Git snapshot tree has an unsupported member mode")
		}
		members = append(members, gitSnapshotTreeMember{Kind: kind, ID: hex.EncodeToString(body[zero+1 : zero+1+objectIDBytes]), Name: name, Mode: mode})
		body = body[zero+1+objectIDBytes:]
	}
	return members, nil
}

func gitSnapshotRootTree(commit []byte, objectIDLength int) (string, error) {
	first, _, found := bytes.Cut(commit, []byte{'\n'})
	tree, foundTree := strings.CutPrefix(string(first), "tree ")
	if !found || !foundTree || !gitDependencyObjectID(tree) || len(tree) != objectIDLength {
		return "", fmt.Errorf("Git commit dependency has no exact tree identity")
	}
	return tree, nil
}

type gitCatFileBatchSession struct {
	ctx    context.Context
	cancel context.CancelFunc
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	reader *bufio.Reader
	stderr *boundedGitOutput
	closed bool
}

func (a *RuntimeAdapter) openCatFileBatch(ctx context.Context, repo string) (*gitCatFileBatchSession, error) {
	batchCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(batchCtx, "git", "--no-replace-objects", "cat-file", "--batch")
	cmd.Dir = repo
	cmd.Env = a.filteredEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, err
	}
	stderr := newBoundedGitOutput(maxOutputBytes)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		cancel()
		return nil, err
	}
	return &gitCatFileBatchSession{
		ctx:    batchCtx,
		cancel: cancel,
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		reader: bufio.NewReader(stdout),
		stderr: stderr,
	}, nil
}

func (s *gitCatFileBatchSession) Close(abort bool) error {
	if s == nil || s.closed {
		return nil
	}
	s.closed = true
	if abort {
		s.cancel()
	}
	_ = s.stdin.Close()
	_ = s.stdout.Close()
	err := s.cmd.Wait()
	s.cancel()
	return err
}

func (s *gitCatFileBatchSession) readObject(kind, id string, remainingGraphBytes int) ([]byte, error) {
	if !gitDependencyObjectID(id) || (kind != "commit" && kind != "tree" && kind != "blob") {
		return nil, fmt.Errorf("Git dependency requires an exact commit/tree/blob object")
	}
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := io.WriteString(s.stdin, id+"\n"); err != nil {
		return nil, fmt.Errorf("Git dependency object %s/%s was not read: %w", kind, id, err)
	}
	header, err := s.reader.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("Git dependency object %s/%s was not read: %w", kind, id, err)
	}
	header = strings.TrimSuffix(header, "\n")
	parts := strings.Split(header, " ")
	if len(parts) == 2 && parts[0] == id && parts[1] == "missing" {
		return nil, fmt.Errorf("Git dependency object %s/%s was not read: missing", kind, id)
	}
	if len(parts) != 3 || parts[0] != id {
		return nil, fmt.Errorf("Git dependency object %s/%s returned unexpected batch header %q", kind, id, header)
	}
	if parts[1] != kind {
		return nil, fmt.Errorf("Git dependency object %s/%s returned unexpected type %q", kind, id, parts[1])
	}
	size, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || size < 0 {
		return nil, fmt.Errorf("Git dependency object %s/%s returned invalid size %q", kind, id, parts[2])
	}
	if size > int64(gitSnapshotMaxObjectBytes) {
		return nil, fmt.Errorf("Git dependency object %s/%s was not completely retained: stdout=%d stderr=%d limit=%d", kind, id, size, s.stderr.TotalBytes(), gitSnapshotMaxObjectBytes)
	}
	if remainingGraphBytes >= 0 && size > int64(remainingGraphBytes) {
		return nil, fmt.Errorf("Git snapshot exceeds complete object bytes limit %d", gitSnapshotMaxBytes)
	}
	body := make([]byte, int(size))
	if _, err := io.ReadFull(s.reader, body); err != nil {
		return nil, fmt.Errorf("Git dependency object %s/%s was not completely retained: %w", kind, id, err)
	}
	delim, err := s.reader.ReadByte()
	if err != nil || delim != '\n' {
		return nil, fmt.Errorf("Git dependency object %s/%s batch framing invalid", kind, id)
	}
	if s.stderr.TotalBytes() > maxOutputBytes {
		return nil, fmt.Errorf("Git dependency object %s/%s was not completely retained: stdout=%d stderr=%d limit=%d", kind, id, size, s.stderr.TotalBytes(), maxOutputBytes)
	}
	if err := validateGitSnapshotObject(gitSnapshotObject{Kind: kind, ID: id, Body: body}); err != nil {
		return nil, err
	}
	return body, nil
}

// readCommitObjectGraph retains exactly the named commit and its complete
// reachable tree/blob graph, not its parent history. Every body independently
// verifies its Git object ID; duplicate content is read once. Any missing,
// unsupported or over-budget member fails the entire capture, never a prefix.
func (a *RuntimeAdapter) readCommitObjectGraph(ctx context.Context, repo, commitID string) (objects []gitSnapshotObject, retErr error) {
	if !gitDependencyObjectID(commitID) {
		return nil, fmt.Errorf("Git snapshot requires an exact commit identity")
	}
	timeout := a.timeout
	if timeout <= 0 {
		timeout = DefaultCommandTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	batch, err := a.openCatFileBatch(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer func() {
		closeErr := batch.Close(retErr != nil)
		if retErr == nil && closeErr != nil {
			retErr = fmt.Errorf("Git snapshot batch reader failed: %w", closeErr)
			objects = nil
		}
	}()
	objects = []gitSnapshotObject{}
	seen := map[string]string{}
	heights := map[string]int{}
	byteCount := 0
	var read func(string, string, int) error
	read = func(kind, id string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > gitSnapshotMaxDepth {
			return fmt.Errorf("Git snapshot exceeds complete tree depth limit %d", gitSnapshotMaxDepth)
		}
		if prior, found := seen[id]; found {
			if prior != kind {
				return fmt.Errorf("Git snapshot object has conflicting member kinds")
			}
			if depth+heights[id] > gitSnapshotMaxDepth {
				return fmt.Errorf("Git snapshot exceeds complete tree depth limit %d", gitSnapshotMaxDepth)
			}
			return nil
		}
		if len(objects) >= gitSnapshotMaxObjects {
			return fmt.Errorf("Git snapshot exceeds complete object count limit %d", gitSnapshotMaxObjects)
		}
		remaining := gitSnapshotMaxBytes - byteCount
		body, err := batch.readObject(kind, id, remaining)
		if err != nil {
			return err
		}
		byteCount += len(body)
		if byteCount > gitSnapshotMaxBytes {
			return fmt.Errorf("Git snapshot exceeds complete object bytes limit %d", gitSnapshotMaxBytes)
		}
		seen[id] = kind
		objects = append(objects, gitSnapshotObject{Kind: kind, ID: id, Body: body})
		switch kind {
		case "commit":
			tree, err := gitSnapshotRootTree(body, len(commitID))
			if err != nil {
				return err
			}
			if err := read("tree", tree, depth+1); err != nil {
				return err
			}
			heights[id] = heights[tree] + 1
		case "tree":
			members, err := parseGitSnapshotTree(body, len(commitID)/2)
			if err != nil {
				return err
			}
			for _, member := range members {
				if err := read(member.Kind, member.ID, depth+1); err != nil {
					return err
				}
				if height := heights[member.ID] + 1; height > heights[id] {
					heights[id] = height
				}
			}
		}
		return nil
	}
	if err := read("commit", commitID, 0); err != nil {
		return nil, err
	}
	return objects, nil
}

// preflightCommitSnapshotBudget validates the staged snapshot against the
// object count, object byte, total byte, and tree depth limits before
// `git commit` advances HEAD.
//
// Stage 1 is strictly read-only (`git ls-files --stage -z` + `cat-file --batch-check`)
// and rejects oversized blobs, unsupported modes/submodules, and blob counts
// that cannot fit within the snapshot budget with zero writes to `.git/objects/`.
//
// Stage 2 runs `git write-tree` only after Stage 1 passes. It never modifies
// the working tree or HEAD (in the rare case of a borderline tree overflow, an
// unreachable loose tree object may remain in `.git/objects/`), and verifies
// exact tree grammar, depth, total object count, and total byte budget.
func (a *RuntimeAdapter) preflightCommitSnapshotBudget(ctx context.Context, repoRoot, headCommit, message string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = DefaultCommandTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Stage 1: read-only staged index inspection + batch-check blob sizes.
	uniqueBlobs, err := a.listStagedUniqueBlobs(runCtx, repoRoot)
	if err != nil {
		return err
	}
	if len(uniqueBlobs)+2 > gitSnapshotMaxObjects {
		return fmt.Errorf("Git snapshot exceeds complete object count limit %d", gitSnapshotMaxObjects)
	}
	if len(uniqueBlobs) > 0 {
		if err := a.checkBlobBudgetBatch(runCtx, repoRoot, uniqueBlobs); err != nil {
			return err
		}
	}

	// Stage 2: write-tree (does not touch working tree or HEAD) and verify tree graph.
	treeRaw, err := a.gitOutput(runCtx, repoRoot, timeout, "--no-replace-objects", "write-tree")
	if err != nil {
		return fmt.Errorf("Git snapshot preflight write-tree failed: %w", err)
	}
	rootTreeID := strings.TrimSuffix(treeRaw, "\n")
	if !gitDependencyObjectID(rootTreeID) {
		return fmt.Errorf("Git snapshot preflight write-tree did not return an exact tree identity")
	}
	return a.verifyTreeBudget(runCtx, repoRoot, rootTreeID, headCommit, message)
}

func (a *RuntimeAdapter) listStagedUniqueBlobs(ctx context.Context, repoRoot string) ([]string, error) {
	lsCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(lsCtx, "git", "--no-replace-objects", "ls-files", "--stage", "-z")
	cmd.Dir = repoRoot
	cmd.Env = a.filteredEnv()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := newBoundedGitOutput(maxOutputBytes)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		return nil, err
	}
	reader := bufio.NewReader(stdout)
	seen := map[string]struct{}{}
	var blobs []string
	var scanErr error
	for {
		record, readErr := reader.ReadBytes(0)
		if len(record) > 0 {
			if record[len(record)-1] != 0 {
				scanErr = fmt.Errorf("Git index stage entry is incomplete")
				break
			}
			entry := record[:len(record)-1]
			header, _, found := bytes.Cut(entry, []byte{'\t'})
			if !found {
				scanErr = fmt.Errorf("Git index stage entry is malformed")
				break
			}
			fields := strings.Split(string(header), " ")
			if len(fields) != 3 {
				scanErr = fmt.Errorf("Git index stage entry has invalid header")
				break
			}
			mode, oid, stage := fields[0], fields[1], fields[2]
			if stage != "0" {
				scanErr = fmt.Errorf("Git snapshot cannot commit unmerged index entries")
				break
			}
			if !gitDependencyObjectID(oid) {
				scanErr = fmt.Errorf("Git index entry has invalid object identity")
				break
			}
			switch mode {
			case "100644", "100755", "120000":
			case "160000":
				scanErr = fmt.Errorf("Git snapshot cannot prove submodule contents")
			default:
				scanErr = fmt.Errorf("Git snapshot tree has an unsupported member mode")
			}
			if scanErr != nil {
				break
			}
			if _, exists := seen[oid]; !exists {
				seen[oid] = struct{}{}
				blobs = append(blobs, oid)
				if len(blobs)+2 > gitSnapshotMaxObjects {
					scanErr = fmt.Errorf("Git snapshot exceeds complete object count limit %d", gitSnapshotMaxObjects)
					break
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			scanErr = readErr
			break
		}
	}
	if scanErr != nil {
		cancel()
	}
	_ = stdout.Close()
	waitErr := cmd.Wait()
	if scanErr != nil {
		return nil, scanErr
	}
	if waitErr != nil {
		return nil, fmt.Errorf("Git index stage inspection failed: %w", waitErr)
	}
	return blobs, nil
}

func (a *RuntimeAdapter) checkBlobBudgetBatch(ctx context.Context, repoRoot string, oids []string) error {
	checkCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(checkCtx, "git", "--no-replace-objects", "cat-file", "--batch-check")
	cmd.Dir = repoRoot
	cmd.Env = a.filteredEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	stderr := newBoundedGitOutput(maxOutputBytes)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return err
	}
	writeErrCh := make(chan error, 1)
	go func() {
		var writeErr error
		for _, oid := range oids {
			if checkCtx.Err() != nil {
				writeErr = checkCtx.Err()
				break
			}
			if _, err := io.WriteString(stdin, oid+"\n"); err != nil {
				writeErr = err
				break
			}
		}
		_ = stdin.Close()
		writeErrCh <- writeErr
	}()
	reader := bufio.NewReader(stdout)
	var totalBytes int64
	var checkErr error
	for _, oid := range oids {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			checkErr = fmt.Errorf("Git dependency object blob/%s was not read: %w", oid, readErr)
			break
		}
		line = strings.TrimSuffix(line, "\n")
		parts := strings.Split(line, " ")
		if len(parts) == 2 && parts[0] == oid && parts[1] == "missing" {
			checkErr = fmt.Errorf("Git dependency object blob/%s was not read: missing", oid)
			break
		}
		if len(parts) != 3 || parts[0] != oid || parts[1] != "blob" {
			checkErr = fmt.Errorf("Git dependency object blob/%s returned unexpected batch-check header %q", oid, line)
			break
		}
		size, parseErr := strconv.ParseInt(parts[2], 10, 64)
		if parseErr != nil || size < 0 {
			checkErr = fmt.Errorf("Git dependency object blob/%s returned invalid size %q", oid, parts[2])
			break
		}
		if size > int64(gitSnapshotMaxObjectBytes) {
			checkErr = fmt.Errorf("Git dependency object blob/%s was not completely retained: stdout=%d stderr=%d limit=%d", oid, size, stderr.TotalBytes(), gitSnapshotMaxObjectBytes)
			break
		}
		totalBytes += size
		if totalBytes > int64(gitSnapshotMaxBytes) {
			checkErr = fmt.Errorf("Git snapshot exceeds complete object bytes limit %d", gitSnapshotMaxBytes)
			break
		}
	}
	if checkErr != nil {
		cancel()
	}
	_ = stdout.Close()
	writeErr := <-writeErrCh
	waitErr := cmd.Wait()
	if checkErr != nil {
		return checkErr
	}
	if writeErr != nil {
		return fmt.Errorf("Git snapshot batch-check write failed: %w", writeErr)
	}
	if waitErr != nil {
		return fmt.Errorf("Git snapshot batch-check failed: %w", waitErr)
	}
	return nil
}

func (a *RuntimeAdapter) verifyTreeBudget(ctx context.Context, repoRoot, rootTreeID, headCommit, message string) (retErr error) {
	batch, err := a.openCatFileBatch(ctx, repoRoot)
	if err != nil {
		return err
	}
	defer func() {
		closeErr := batch.Close(retErr != nil)
		if retErr == nil && closeErr != nil {
			retErr = fmt.Errorf("Git snapshot batch reader failed: %w", closeErr)
		}
	}()
	// Reserve 1 object slot and conservative lower bound for the commit object.
	objectCount := 1
	byteCount := len("tree ") + len(rootTreeID) + 1 + len(message) + 1 + 64
	if headCommit != "" {
		byteCount += len("parent ") + len(headCommit) + 1
	}
	if byteCount > gitSnapshotMaxBytes {
		return fmt.Errorf("Git snapshot exceeds complete object bytes limit %d", gitSnapshotMaxBytes)
	}
	seen := map[string]string{}
	heights := map[string]int{}
	objectIDBytes := len(rootTreeID) / 2
	var visit func(kind, id string, depth int) error
	visit = func(kind, id string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > gitSnapshotMaxDepth {
			return fmt.Errorf("Git snapshot exceeds complete tree depth limit %d", gitSnapshotMaxDepth)
		}
		if prior, found := seen[id]; found {
			if prior != kind {
				return fmt.Errorf("Git snapshot object has conflicting member kinds")
			}
			if depth+heights[id] > gitSnapshotMaxDepth {
				return fmt.Errorf("Git snapshot exceeds complete tree depth limit %d", gitSnapshotMaxDepth)
			}
			return nil
		}
		if objectCount >= gitSnapshotMaxObjects {
			return fmt.Errorf("Git snapshot exceeds complete object count limit %d", gitSnapshotMaxObjects)
		}
		remaining := gitSnapshotMaxBytes - byteCount
		body, err := batch.readObject(kind, id, remaining)
		if err != nil {
			return err
		}
		byteCount += len(body)
		if byteCount > gitSnapshotMaxBytes {
			return fmt.Errorf("Git snapshot exceeds complete object bytes limit %d", gitSnapshotMaxBytes)
		}
		seen[id] = kind
		objectCount++
		if kind == "tree" {
			members, err := parseGitSnapshotTree(body, objectIDBytes)
			if err != nil {
				return err
			}
			for _, member := range members {
				if err := visit(member.Kind, member.ID, depth+1); err != nil {
					return err
				}
				if height := heights[member.ID] + 1; height > heights[id] {
					heights[id] = height
				}
			}
		}
		return nil
	}
	return visit("tree", rootTreeID, 1)
}
