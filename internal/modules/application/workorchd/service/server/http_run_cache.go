package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/content"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func (s *serverState) readRunStatusWithWait(ctx context.Context, runID string, values url.Values) (projectioncontract.RunStatus, bool, error) {
	waitState := strings.TrimSpace(values.Get("waitState"))
	timeout := durationFromMillisQuery(values, "waitTimeoutMillis", 0, 30*time.Second)
	interval := durationFromMillisQuery(values, "waitIntervalMillis", 50*time.Millisecond, time.Second)
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	if cached, ok := s.cachedRunSnapshot(ctx, runID); ok {
		status := readmodelprojection.RunProjection().Status(cached)
		if waitState == "" || status.State == waitState {
			return status, waitState == "" || status.State == waitState, nil
		}
	}
	if waitState == "" || timeout <= 0 {
		item, err := s.readRunStatus(ctx, s.config.Backend, s.config.DataRoot, runID)
		matched := waitState == "" || item.State == waitState
		if err == nil && matched {
			s.warmRunSnapshotCache(ctx, runID, item.State)
		}
		return item, matched, err
	}
	deadline := time.Now().Add(timeout)
	for {
		notify := s.runStatusWaitNotify()
		item, err := s.readRunStatus(ctx, s.config.Backend, s.config.DataRoot, runID)
		if err != nil {
			return projectioncontract.RunStatus{}, false, err
		}
		if item.State == waitState {
			s.warmRunSnapshotCache(ctx, runID, item.State)
			return item, true, nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return item, false, nil
		}
		sleepFor := interval
		if remaining < sleepFor {
			sleepFor = remaining
		}
		timer := time.NewTimer(sleepFor)
		select {
		case <-ctx.Done():
			timer.Stop()
			return projectioncontract.RunStatus{}, false, ctx.Err()
		case <-notify:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func requestRunWorkspaceContext(ctx context.Context, r *http.Request) context.Context {
	if r == nil {
		return ctx
	}
	workspaceID, _, _, ok := workspaceRunActionFromPath(r.URL.Path)
	if !ok {
		workspaceID = strings.TrimSpace(r.URL.Query().Get("workspaceId"))
	}
	if workspaceID == "" {
		return ctx
	}
	return common.ContextWithRuntimeWorkspaceID(ctx, common.WorkspaceID(workspaceID))
}

func (s *serverState) warmRunSnapshotCache(ctx context.Context, runID string, state string) {
	if s == nil || strings.TrimSpace(runID) == "" || !terminalRunState(state) {
		return
	}
	if _, ok := s.cachedRunSnapshot(ctx, runID); ok {
		return
	}
	if ctx != nil {
		select {
		case <-ctx.Done():
			return
		default:
		}
	}
	if _, ok := s.ensureRunSnapshotInflight(ctx, runID); ok {
		return
	}
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if !s.scheduleBackground("run_snapshot_cache_warm", func(context.Context) {
		warmCtx, cancel := context.WithTimeout(s.backgroundContext(), runSnapshotCacheTTL)
		defer cancel()
		if workspaceID != "" {
			warmCtx = common.ContextWithRuntimeWorkspaceID(warmCtx, workspaceID)
		}
		defer s.finishRunSnapshotInflight(warmCtx, runID)
		item, err := s.readRunSnapshot(warmCtx, s.config.Backend, s.config.DataRoot, runID)
		s.completeRunSnapshotInflight(warmCtx, runID, item, err)
	}) {
		s.completeRunSnapshotInflight(ctx, runID, readmodelcore.RunSnapshotState{}, common.ErrConflict)
		s.finishRunSnapshotInflight(ctx, runID)
	}
}

func (s *serverState) readRunSnapshotCached(ctx context.Context, runID string) (readmodelcore.RunSnapshotState, error) {
	if cached, ok := s.cachedRunSnapshot(ctx, runID); ok {
		return cached, nil
	}
	if item, err, ok := s.waitRunSnapshotInflight(ctx, runID); ok {
		return item, err
	}
	item, err := s.readRunSnapshot(ctx, s.config.Backend, s.config.DataRoot, runID)
	if err != nil {
		return readmodelcore.RunSnapshotState{}, err
	}
	s.cacheRunSnapshot(item)
	return item, nil
}

func (s *serverState) readWorkspaceSnapshotCached(ctx context.Context, workspaceID string) (readmodelcore.WorkspaceSnapshotState, error) {
	return s.readWorkspaceSnapshotSingleflight(ctx, "observability", workspaceID, s.readWorkspaceSnapshot)
}

func (s *serverState) readWorkspaceDetailSnapshotCached(ctx context.Context, workspaceID string) (readmodelcore.WorkspaceSnapshotState, error) {
	return s.readWorkspaceSnapshotSingleflight(ctx, "detail", workspaceID, s.readWorkspaceDetailSnapshot)
}

// readWorkspaceSnapshotSingleflight coalesces concurrent workspace projection
// loads and may inject a terminal cached Run snapshot via
// readmodelcore.ContextWithCachedRunSnapshot. By contract this helper is
// strictly restricted to pure read-only GET projection routes; write routes
// must never read cached snapshots from request context or runSnapshotCache.
func (s *serverState) readWorkspaceSnapshotSingleflight(
	ctx context.Context,
	view string,
	workspaceID string,
	loader ReadWorkspaceSnapshotFunc,
) (readmodelcore.WorkspaceSnapshotState, error) {
	if s == nil || loader == nil {
		return readmodelcore.WorkspaceSnapshotState{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return readmodelcore.WorkspaceSnapshotState{}, err
	}
	trimmedID := strings.TrimSpace(workspaceID)
	if trimmedID == "" {
		return loader(ctx, s.config.Backend, s.config.DataRoot, workspaceID)
	}
	flightKey := view + "::" + trimmedID

	s.workspaceSnapshotInflightMu.Lock()
	if s.workspaceSnapshotInflights == nil {
		s.workspaceSnapshotInflights = map[string]*workspaceSnapshotInflight{}
	}
	inflight := s.workspaceSnapshotInflights[flightKey]
	if inflight == nil {
		inflight = &workspaceSnapshotInflight{done: make(chan struct{})}
		s.workspaceSnapshotInflights[flightKey] = inflight
		s.workspaceSnapshotInflightMu.Unlock()

		baseCtx := context.WithoutCancel(ctx)
		go func() {
			var item readmodelcore.WorkspaceSnapshotState
			var err error
			defer func() {
				if recovered := recover(); recovered != nil {
					item = readmodelcore.WorkspaceSnapshotState{}
					err = fmt.Errorf("%w: workspace snapshot loader panic: %v", common.ErrConflict, recovered)
				}
				s.workspaceSnapshotInflightMu.Lock()
				delete(s.workspaceSnapshotInflights, flightKey)
				inflight.snapshot = item
				inflight.err = err
				close(inflight.done)
				s.workspaceSnapshotInflightMu.Unlock()
			}()

			loadCtx, cancel := context.WithTimeout(baseCtx, runSnapshotCacheTTL)
			defer cancel()
			stop := context.AfterFunc(s.backgroundContext(), cancel)
			defer stop()
			if cachedRun, ok := s.waitWorkspaceRunSnapshot(loadCtx, trimmedID); ok {
				loadCtx = readmodelcore.ContextWithCachedRunSnapshot(loadCtx, cachedRun)
			}
			item, err = loader(loadCtx, s.config.Backend, s.config.DataRoot, workspaceID)
		}()
	} else {
		s.workspaceSnapshotInflightMu.Unlock()
	}

	select {
	case <-ctx.Done():
		return readmodelcore.WorkspaceSnapshotState{}, ctx.Err()
	case <-inflight.done:
		return inflight.snapshot, inflight.err
	}
}

func (s *serverState) waitWorkspaceRunSnapshot(ctx context.Context, workspaceID string) (readmodelcore.RunSnapshotState, bool) {
	if s == nil || strings.TrimSpace(workspaceID) == "" {
		return readmodelcore.RunSnapshotState{}, false
	}
	prefix := strings.TrimSpace(workspaceID) + "/"
	s.runSnapshotCacheMu.Lock()
	var waits []*runSnapshotInflight
	for key, entry := range s.runSnapshotEntries {
		if entry != nil && entry.inflight != nil && strings.HasPrefix(key, prefix) {
			waits = append(waits, entry.inflight)
		}
	}
	s.runSnapshotCacheMu.Unlock()
	for _, inflight := range waits {
		select {
		case <-ctx.Done():
			return readmodelcore.RunSnapshotState{}, false
		case <-inflight.done:
		}
	}
	return s.cachedRunSnapshotByWorkspace(workspaceID)
}

func (s *serverState) readArtifactContentCached(ctx context.Context, artifactURI string) (content.ArtifactContent, error) {
	return s.readArtifactContent(ctx, s.config.Backend, s.config.DataRoot, artifactURI)
}

func (s *serverState) readRunObservabilityCached(ctx context.Context, runID string) (readmodelcore.RunObservabilityState, error) {
	item, err := s.readRunObservability(ctx, s.config.Backend, s.config.DataRoot, runID)
	if err != nil {
		return readmodelcore.RunObservabilityState{}, err
	}
	return item, nil
}

func (s *serverState) cachedRunSnapshot(ctx context.Context, runID string) (readmodelcore.RunSnapshotState, bool) {
	if s == nil || strings.TrimSpace(runID) == "" {
		return readmodelcore.RunSnapshotState{}, false
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	key := runSnapshotCacheKey(ctx, runID)
	entry := s.runSnapshotEntries[key]
	cached, ok := freshRunSnapshotCachedEntry(entry, time.Now())
	if !ok {
		s.clearRunSnapshotCachedEntryLocked(key, entry)
		if common.RuntimeWorkspaceIDFromContext(ctx) != "" {
			return readmodelcore.RunSnapshotState{}, false
		}
		return s.cachedRunSnapshotByBareRunIDLocked(runID)
	}
	return cached.snapshot, true
}

func (s *serverState) cachedRunSnapshotByBareRunIDLocked(runID string) (readmodelcore.RunSnapshotState, bool) {
	now := time.Now()
	var ret readmodelcore.RunSnapshotState
	count := 0
	for key, entry := range s.runSnapshotEntries {
		cached, ok := freshRunSnapshotCachedEntry(entry, now)
		if !ok {
			s.clearRunSnapshotCachedEntryLocked(key, entry)
			continue
		}
		if cached.snapshot.Run.ID == runID {
			ret = cached.snapshot
			count++
		}
	}
	return ret, count == 1
}

func (s *serverState) cachedRunSnapshotByWorkspace(workspaceID string) (readmodelcore.RunSnapshotState, bool) {
	if s == nil || strings.TrimSpace(workspaceID) == "" {
		return readmodelcore.RunSnapshotState{}, false
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	now := time.Now()
	var ret readmodelcore.RunSnapshotState
	count := 0
	for key, entry := range s.runSnapshotEntries {
		cached, ok := freshRunSnapshotCachedEntry(entry, now)
		if !ok {
			s.clearRunSnapshotCachedEntryLocked(key, entry)
			continue
		}
		if cached.snapshot.Run.WorkspaceID == workspaceID {
			ret = cached.snapshot
			count++
		}
	}
	return ret, count == 1
}

func (s *serverState) ensureRunSnapshotInflight(ctx context.Context, runID string) (*runSnapshotInflight, bool) {
	if s == nil || strings.TrimSpace(runID) == "" {
		return nil, true
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	key := runSnapshotCacheKey(ctx, runID)
	entry := s.ensureRunSnapshotEntryLocked(key)
	if entry.inflight != nil {
		return entry.inflight, true
	}
	current := &runSnapshotInflight{done: make(chan struct{})}
	entry.inflight = current
	return current, false
}

func (s *serverState) waitRunSnapshotInflight(ctx context.Context, runID string) (readmodelcore.RunSnapshotState, error, bool) {
	if s == nil || strings.TrimSpace(runID) == "" {
		return readmodelcore.RunSnapshotState{}, nil, false
	}
	s.runSnapshotCacheMu.Lock()
	key := runSnapshotCacheKey(ctx, runID)
	entry := s.runSnapshotEntries[key]
	var current *runSnapshotInflight
	if entry != nil {
		current = entry.inflight
	}
	s.runSnapshotCacheMu.Unlock()
	if current == nil {
		return readmodelcore.RunSnapshotState{}, nil, false
	}
	select {
	case <-ctx.Done():
		return readmodelcore.RunSnapshotState{}, ctx.Err(), true
	case <-current.done:
		return current.snapshot, current.err, true
	}
}

func (s *serverState) completeRunSnapshotInflight(ctx context.Context, runID string, snapshot readmodelcore.RunSnapshotState, err error) {
	if s == nil || strings.TrimSpace(runID) == "" {
		return
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	key := runSnapshotCacheKey(ctx, runID)
	entry := s.runSnapshotEntries[key]
	if entry == nil || entry.inflight == nil {
		return
	}
	current := entry.inflight
	current.snapshot = snapshot
	current.err = err
	if err == nil && snapshot.Run.ID != "" && terminalRunState(snapshot.Run.State) {
		cacheKey := runSnapshotCacheKeyForSnapshot(snapshot)
		cacheEntry := s.ensureRunSnapshotEntryLocked(cacheKey)
		cacheEntry.cached = cachedRunSnapshot{snapshot: snapshot, cachedAt: time.Now()}
		cacheEntry.hasCache = true
	}
	close(current.done)
}

func (s *serverState) finishRunSnapshotInflight(ctx context.Context, runID string) {
	if s == nil || strings.TrimSpace(runID) == "" {
		return
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	key := runSnapshotCacheKey(ctx, runID)
	entry := s.runSnapshotEntries[key]
	if entry == nil {
		return
	}
	entry.inflight = nil
	if !entry.hasCache {
		delete(s.runSnapshotEntries, key)
	}
}

func (s *serverState) cachedRunSnapshotByArtifactURI(artifactURI string) (readmodelcore.RunSnapshotState, bool) {
	if s == nil || strings.TrimSpace(artifactURI) == "" {
		return readmodelcore.RunSnapshotState{}, false
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	now := time.Now()
	for key, entry := range s.runSnapshotEntries {
		cached, ok := freshRunSnapshotCachedEntry(entry, now)
		if !ok {
			s.clearRunSnapshotCachedEntryLocked(key, entry)
			continue
		}
		for _, artifact := range cached.snapshot.Artifacts {
			if strings.TrimSpace(artifact.URI) == artifactURI {
				return cached.snapshot, true
			}
		}
	}
	return readmodelcore.RunSnapshotState{}, false
}

func (s *serverState) cacheRunSnapshot(snapshot readmodelcore.RunSnapshotState) {
	if s == nil || snapshot.Run.ID == "" || !terminalRunState(snapshot.Run.State) {
		return
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	entry := s.ensureRunSnapshotEntryLocked(runSnapshotCacheKeyForSnapshot(snapshot))
	entry.cached = cachedRunSnapshot{snapshot: snapshot, cachedAt: time.Now()}
	entry.hasCache = true
}

func runSnapshotCacheKey(ctx context.Context, runID string) string {
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if workspaceID == "" {
		return "/" + strings.TrimSpace(runID)
	}
	return string(workspaceID) + "/" + strings.TrimSpace(runID)
}

func runSnapshotCacheKeyForSnapshot(snapshot readmodelcore.RunSnapshotState) string {
	if snapshot.Run.WorkspaceID == "" {
		return "/" + snapshot.Run.ID
	}
	return snapshot.Run.WorkspaceID + "/" + snapshot.Run.ID
}

func (s *serverState) clearRunSnapshotCache() {
	if s == nil {
		return
	}
	s.runSnapshotCacheMu.Lock()
	defer s.runSnapshotCacheMu.Unlock()
	for key, entry := range s.runSnapshotEntries {
		if entry == nil {
			delete(s.runSnapshotEntries, key)
			continue
		}
		entry.cached = cachedRunSnapshot{}
		entry.hasCache = false
		if entry.inflight == nil {
			delete(s.runSnapshotEntries, key)
		}
	}
}

func (s *serverState) ensureRunSnapshotEntryLocked(key string) *runSnapshotCacheEntry {
	if s.runSnapshotEntries == nil {
		s.runSnapshotEntries = map[string]*runSnapshotCacheEntry{}
	}
	entry := s.runSnapshotEntries[key]
	if entry == nil {
		entry = &runSnapshotCacheEntry{}
		s.runSnapshotEntries[key] = entry
	}
	return entry
}

func (s *serverState) clearRunSnapshotCachedEntryLocked(key string, entry *runSnapshotCacheEntry) {
	if entry == nil {
		return
	}
	entry.cached = cachedRunSnapshot{}
	entry.hasCache = false
	if entry.inflight == nil {
		delete(s.runSnapshotEntries, key)
	}
}

func freshRunSnapshotCachedEntry(entry *runSnapshotCacheEntry, now time.Time) (cachedRunSnapshot, bool) {
	if entry == nil || !entry.hasCache {
		return cachedRunSnapshot{}, false
	}
	if now.Sub(entry.cached.cachedAt) > runSnapshotCacheTTL {
		return cachedRunSnapshot{}, false
	}
	return entry.cached, true
}

func (s *serverState) runStatusWaitNotify() <-chan struct{} {
	if s == nil {
		return closedNotifyChannel()
	}
	s.runStatusNotifyMu.Lock()
	defer s.runStatusNotifyMu.Unlock()
	if s.runStatusNotify == nil {
		s.runStatusNotify = make(chan struct{})
	}
	return s.runStatusNotify
}

func (s *serverState) notifyRunStatusChanged() {
	if s == nil {
		return
	}
	s.clearRunSnapshotCache()
	s.notifyRunStatusWaiters()
}

func (s *serverState) notifyRunStatusChangedForRun(run appmodelcore.Run) {
	if s == nil {
		return
	}
	s.clearRunSnapshotCache()
	warmCtx := context.Background()
	if wsID := strings.TrimSpace(run.WorkspaceID); wsID != "" {
		warmCtx = common.ContextWithRuntimeWorkspaceID(warmCtx, common.WorkspaceID(wsID))
	}
	s.warmRunSnapshotCache(warmCtx, run.ID, run.State)
	s.notifyRunStatusWaiters()
}

func (s *serverState) notifyRunStatusWaiters() {
	if s == nil {
		return
	}
	s.runStatusNotifyMu.Lock()
	defer s.runStatusNotifyMu.Unlock()
	if s.runStatusNotify == nil {
		s.runStatusNotify = make(chan struct{})
		return
	}
	close(s.runStatusNotify)
	s.runStatusNotify = make(chan struct{})
}

func closedNotifyChannel() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func durationFromMillisQuery(values url.Values, key string, fallback time.Duration, maxValue time.Duration) time.Duration {
	raw := strings.TrimSpace(values.Get(key))
	if raw == "" {
		return fallback
	}
	millis, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || millis < 0 {
		return fallback
	}
	ret := time.Duration(millis) * time.Millisecond
	if maxValue > 0 && ret > maxValue {
		return maxValue
	}
	return ret
}

func runIDsFromDecisions(items []projectioncontract.Decision) []string {
	ret := make([]string, 0, len(items))
	for _, item := range items {
		ret = append(ret, item.RunID)
	}
	return ret
}

func runIDsFromApprovals(items []projectioncontract.Approval) []string {
	ret := make([]string, 0, len(items))
	for _, item := range items {
		ret = append(ret, item.RunID)
	}
	return ret
}

func uniqueNonEmptyStrings(items []string) []string {
	seen := map[string]struct{}{}
	ret := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, item)
	}
	return ret
}
