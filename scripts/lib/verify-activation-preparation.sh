#!/usr/bin/env bash

workorch_verify_prepare_workspace_activation() {
  local base_url="$1"
  local workspace_id="$2"
  local request_prefix="$3"
  local artifact_dir="$4"

  local prep_base="$base_url/api/v1/workorch/workspaces/$workspace_id/activation-preparation"
  local get_file="$artifact_dir/${request_prefix}-prep-get.json"
  local init_file="$artifact_dir/${request_prefix}-prep-init.json"
  local check_file="$artifact_dir/${request_prefix}-prep-check.json"

  curl -fsS "$prep_base" >"$get_file"
  local prep_state rev
  read -r prep_state rev < <(python3 - "$get_file" <<'PY'
import json
import sys

prep = json.load(open(sys.argv[1], encoding="utf-8")).get("preparation") or {}
state = prep.get("operationState") or ""
rev = prep.get("workspaceRevision")
if not isinstance(rev, int):
    raise SystemExit("activation-preparation GET 缺少 workspaceRevision")
print(state, rev)
PY
)
  if [[ "$prep_state" == "completed" ]]; then
    return 0
  fi

  curl -fsS -X POST "$prep_base/initialize-resources" \
    -H 'Content-Type: application/json' \
    -d '{"requestId":"'"${request_prefix}-init"'","expectedWorkspaceRevision":'"$rev"'}' >"$init_file"
  rev="$(python3 - "$init_file" <<'PY'
import json
import sys

prep = json.load(open(sys.argv[1], encoding="utf-8")).get("preparation") or {}
inits = prep.get("resourceInitializations") or []
if not inits or inits[-1].get("state") != "completed":
    raise SystemExit(f"activation-preparation initialize-resources 未完成: {inits}")
rev = prep.get("workspaceRevision")
if not isinstance(rev, int):
    raise SystemExit("activation-preparation initialize-resources 缺少 workspaceRevision")
print(rev)
PY
)"

  curl -fsS -X POST "$prep_base/check" \
    -H 'Content-Type: application/json' \
    -d '{"requestId":"'"${request_prefix}-check"'","expectedWorkspaceRevision":'"$rev"'}' >"$check_file"
  python3 - "$check_file" <<'PY'
import json
import sys

prep = json.load(open(sys.argv[1], encoding="utf-8")).get("preparation") or {}
record = prep.get("record") or {}
completions = record.get("completions") or []
if prep.get("operationState") != "completed" or len(completions) < 1:
    raise SystemExit(f"activation-preparation check 未完成: state={prep.get('operationState')} completions={len(completions)}")
PY
}
