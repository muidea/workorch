#!/usr/bin/env python3
"""Deterministic C12 candidate mock for the managed MCP verifier.

The mock treats the provider prompt as an untrusted transport. It reads only
the current sealed C3 authority and emits exactly the fields retained by the
Runtime candidate wire contract. Locally-derived binding/target authority is
never echoed; provider-selectable MCP parameters come from the exact sealed
validation recipe. It never puts a raw CWI ID on an operation.
"""

import argparse
import json
import re
from typing import Any


class MockContractError(ValueError):
    """The verifier prompt is missing a required current-runtime contract."""


def _object(value: Any, *keys: str) -> Any:
    if not isinstance(value, dict):
        return None
    for key in keys:
        if key in value:
            return value[key]
    return None


def _strings(value: Any) -> list[str]:
    if not isinstance(value, list):
        return []
    return [item for item in value if isinstance(item, str) and item]


def _unique(values: list[str]) -> list[str]:
    result: list[str] = []
    seen: set[str] = set()
    for value in values:
        if value and value not in seen:
            seen.add(value)
            result.append(value)
    return result


def _prompt_sections(content: str) -> dict[str, str]:
    sections: dict[str, str] = {}
    for match in re.finditer(r"(?ms)^###\s+([^\n]+)\n(.*?)(?=^###\s+|\Z)", content or ""):
        section_id = match.group(1).strip()
        body = match.group(2).strip()
        if section_id and body:
            sections[section_id] = body
    return sections


def _leading_json_object(body: str, section_id: str) -> dict[str, Any]:
    try:
        value, _ = json.JSONDecoder().raw_decode((body or "").lstrip())
    except json.JSONDecodeError as error:
        raise MockContractError(f"invalid {section_id} JSON: {error}") from error
    if not isinstance(value, dict):
        raise MockContractError(f"{section_id} must start with a JSON object")
    return value


def _current_authority(content: str) -> tuple[dict[str, Any], dict[str, Any], str]:
    sections = _prompt_sections(content)
    body = sections.get("C3.runtime-authority")
    if not body:
        raise MockContractError("missing C3.runtime-authority")
    authority = _leading_json_object(body, "C3.runtime-authority")
    context = _object(authority, "context", "Context")
    if not isinstance(context, dict):
        raise MockContractError("C3.runtime-authority has no context")
    if "C3.runtime-shared-files" in sections:
        shared = _leading_json_object(sections["C3.runtime-shared-files"], "C3.runtime-shared-files")
        context = {**shared, **context}
    return authority, context, sections.get("C4.execution-tail", "")


def _semantic_authority(content: str) -> tuple[dict[str, Any], dict[str, Any], dict[str, Any], str]:
    sections = _prompt_sections(content)
    body = sections.get("C3.semantic-authority")
    if not body:
        raise MockContractError("missing C3.semantic-authority")
    authority = _leading_json_object(body, "C3.semantic-authority")
    manifest = _object(authority, "manifest", "Manifest")
    shared = _leading_json_object(sections["C3.runtime-shared-files"], "C3.runtime-shared-files") if "C3.runtime-shared-files" in sections else {}
    seed = _object(shared, "definitionSeed", "DefinitionSeed") or _object(authority, "definitionSeed", "DefinitionSeed")
    if not isinstance(manifest, dict) or not isinstance(seed, dict):
        raise MockContractError("C3 semantic authority has no manifest or definition seed")
    return authority, manifest, seed, sections.get("C0.runtime-contract", "")


def semantic_plan_payload(user_content: str, expected_server_id: str) -> dict[str, Any]:
    authority, manifest, seed, c0_text = _semantic_authority(user_content)
    plan_step = _object(authority, "planStep", "PlanStep")
    schema = _object(authority, "schema", "Schema") or {}
    properties = _object(schema, "properties", "Properties") or {}
    document_schema = _object(properties, "schemaVersion", "SchemaVersion") or {}
    document_schema_version = _object(document_schema, "const", "Const")
    if not isinstance(document_schema_version, str) or not document_schema_version:
        match = re.search(r'Document schemaVersion const is "([^"]+)"', c0_text)
        document_schema_version = match.group(1) if match else ""
    if not isinstance(document_schema_version, str) or not document_schema_version:
        raise MockContractError("semantic request has no sealed document schema version")
    order_schema = _object(properties, "coverageOrder", "CoverageOrder") or {}
    order_items = _object(order_schema, "items", "Items") or {}
    coverage_order = _unique(_strings(_object(order_items, "enum", "Enum")))
    if not coverage_order:
        coverage_order = _unique([
            _object(item, "id", "ID") or ""
            for item in _object(manifest, "coverageItems", "CoverageItems") or []
            if isinstance(item, dict)
        ])
    if not coverage_order:
        raise MockContractError("semantic request has no bounded coverage order")
    document = {
        "documentKind": "semantic_plan",
        "schemaVersion": document_schema_version,
        "manifestHash": _object(manifest, "hash", "Hash"),
        "definitionSeedHash": _object(manifest, "definitionSeedHash", "DefinitionSeedHash") or _object(seed, "hash", "Hash"),
        "planStep": plan_step,
        "proposals": [],
    }
    if plan_step == "coverage_order":
        document["coverageOrder"] = coverage_order
        return document
    if plan_step != "proof_batch":
        raise MockContractError(f"semantic request has invalid plan step {plan_step!r}")
    batch_id = _object(authority, "batchId", "BatchID")
    batch_sequence = _object(authority, "batchSequence", "BatchSequence")
    batch_coverage = _unique(_strings(_object(authority, "batchCoverageWorkItemIds", "BatchCoverageWorkItemIDs")))
    if not isinstance(batch_id, str) or not batch_id or not isinstance(batch_sequence, int) or isinstance(batch_sequence, bool) or not batch_coverage:
        raise MockContractError("semantic proof batch has incomplete identity")
    if any(coverage_id not in coverage_order for coverage_id in batch_coverage):
        raise MockContractError("semantic proof batch is outside bounded coverage order")
    manifest_coverage = _unique([
        _object(item, "id", "ID") or ""
        for item in _object(manifest, "coverageItems", "CoverageItems") or []
        if isinstance(item, dict)
    ])
    if set(manifest_coverage) != set(batch_coverage):
        raise MockContractError("semantic proof manifest does not match bounded batch coverage")
    obligations = _object(manifest, "proofObligations", "ProofObligations")
    if not isinstance(obligations, list):
        raise MockContractError("semantic proof manifest has no proof obligations")
    declarations: dict[str, str] = {}
    for obligation in obligations:
        coverage_id = _object(obligation, "coverageWorkItemId", "CoverageWorkItemID")
        declaration_ref = _object(obligation, "declarationRef", "DeclarationRef")
        if not isinstance(coverage_id, str) or coverage_id not in batch_coverage:
            raise MockContractError("semantic proof obligation is outside current batch")
        if coverage_id in declarations:
            raise MockContractError(f"duplicate semantic proof obligation for {coverage_id!r}")
        if not isinstance(declaration_ref, str) or not declaration_ref.strip():
            raise MockContractError(f"semantic proof obligation has no declarationRef for {coverage_id!r}")
        # The LLM owner already projects the current declaration (including
        # repair convergence identity). Never reconstruct it from a CWI, an
        # original proof requirement, DefinitionSeed or correction diagnostics.
        declarations[coverage_id] = declaration_ref
    if set(declarations) != set(batch_coverage):
        raise MockContractError("semantic proof obligations do not cover the exact current batch")
    catalog = None
    for candidate in _object(manifest, "ownerCatalogs", "OwnerCatalogs") or []:
        if isinstance(candidate, dict) and _object(candidate, "ownerModuleId", "OwnerModuleID") == "blocks/mcp":
            catalog = candidate
            break
    if not isinstance(catalog, dict):
        raise MockContractError("semantic manifest has no MCP owner catalog")
    selectors = _strings(_object(catalog, "selectorRefs", "SelectorRefs"))
    if expected_server_id not in selectors:
        raise MockContractError("semantic MCP catalog does not contain verifier server")
    recipes = _strings(_object(catalog, "validationRecipeRefs", "ValidationRecipeRefs"))
    expected_prefix = f"mcp/tool_call/{expected_server_id}/"
    recipes = [recipe for recipe in recipes if recipe.startswith(expected_prefix)]
    if len(recipes) != 1:
        raise MockContractError("semantic MCP catalog does not contain one verifier tool recipe")
    proposals = []
    for coverage_id in batch_coverage:
        proposals.append({
            "coverageWorkItemId": coverage_id,
            "ownerModuleId": "blocks/mcp",
            "operationKind": "mcp/tool_call",
            "target": {"policy": "existing_owner_scope", "ownerSelectorRefs": [expected_server_id]},
            "requiredEvidenceKinds": ["validation"],
            "validationRecipeId": recipes[0],
            "declarationRef": declarations[coverage_id],
        })
    document["batchId"] = batch_id
    document["batchSequence"] = batch_sequence
    document["batchCoverageWorkItemIds"] = batch_coverage
    document["proposals"] = proposals
    return document


def _current_focus(context: dict[str, Any]) -> tuple[str, list[str], list[dict[str, Any]]]:
    focus = _object(context, "focus", "Focus")
    if not isinstance(focus, dict):
        raise MockContractError("C3 current focus is missing")
    focus_id = _object(focus, "id", "ID")
    coverage = _unique(_strings(_object(focus, "coverageWorkItemIds", "CoverageWorkItemIDs")))
    bindings = _object(focus, "coverageEvidenceBindings", "CoverageEvidenceBindings")
    if not isinstance(focus_id, str) or not focus_id or not coverage or not isinstance(bindings, list):
        raise MockContractError("C3 current focus is incomplete")
    return focus_id, coverage, [item for item in bindings if isinstance(item, dict)]


def _operation_contract(authority: dict[str, Any], kind: str) -> dict[str, Any]:
    output = _object(authority, "outputContract", "OutputContract")
    contracts = _object(output, "operationContracts", "OperationContracts")
    if not isinstance(contracts, list):
        raise MockContractError("C3 output contract has no operation contracts")
    for contract in contracts:
        if isinstance(contract, dict) and _object(contract, "kind", "Kind") == kind:
            return contract
    raise MockContractError(f"C3 output contract does not authorize {kind!r}")


def _operation_fields(contract: dict[str, Any], key: str) -> set[str]:
    return set(_strings(_object(contract, key, key[0].upper() + key[1:])))


def _operation_parameter_names(contract: dict[str, Any]) -> list[str]:
    names = []
    for parameter in _object(contract, "parameters", "Parameters") or []:
        if not isinstance(parameter, dict):
            continue
        name = _object(parameter, "name", "Name")
        if isinstance(name, str) and name:
            names.append(name)
    return _unique(names)


def _provider_binding_refs(
    contract: dict[str, Any], bindings: list[dict[str, Any]]
) -> list[str]:
    binding_refs: list[str] = []
    authorizations = _object(contract, "bindingAuthorizations", "BindingAuthorizations")
    if not isinstance(authorizations, list):
        raise MockContractError("provider-selectable MCP binding has no authorization")
    for authorization in authorizations:
        if not isinstance(authorization, dict):
            continue
        binding_refs.extend(_strings(_object(authorization, "allowedBindingRefs", "AllowedBindingRefs")))
    binding_refs = _unique(binding_refs)
    if len(binding_refs) != 1:
        raise MockContractError("provider-selectable MCP binding must resolve to exactly one ref")
    by_id = {
        _object(binding, "id", "ID"): binding
        for binding in bindings
        if isinstance(_object(binding, "id", "ID"), str) and _object(binding, "id", "ID")
    }
    for binding_ref in binding_refs:
        binding = by_id.get(binding_ref)
        if not isinstance(binding, dict):
            raise MockContractError(f"provider-selectable MCP binding {binding_ref!r} is absent from C3 focus")
    return binding_refs


def _mcp_recipe_from_sealed_authority(
    contract: dict[str, Any], bindings: list[dict[str, Any]], expected_server_id: str
) -> tuple[str, str]:
    recipes = _unique(_strings(_object(contract, "validationRecipeIds", "ValidationRecipeIDs")))
    if not recipes:
        for binding in bindings:
            for proof in _object(binding, "proofs", "Proofs") or []:
                if not isinstance(proof, dict):
                    continue
                if _object(proof, "evidenceKind", "EvidenceKind") != "validation":
                    continue
                if "mcp/tool_call" not in _strings(_object(proof, "allowedOperationKinds", "AllowedOperationKinds")):
                    continue
                recipe = _object(proof, "validationRecipeId", "ValidationRecipeID")
                if isinstance(recipe, str) and recipe:
                    recipes.append(recipe)
        recipes = _unique(recipes)
    expected_prefix = f"mcp/tool_call/{expected_server_id}/" if expected_server_id else "mcp/tool_call/"
    recipes = [recipe for recipe in recipes if recipe.startswith(expected_prefix)]
    if len(recipes) != 1:
        raise MockContractError("sealed MCP operation must expose one verifier validation recipe")
    prefix = "mcp/tool_call/"
    recipe = recipes[0]
    if not recipe.startswith(prefix):
        raise MockContractError(f"sealed MCP validation recipe {recipe!r} has invalid identity")
    server_and_tool = recipe[len(prefix):]
    server_id, separator, tool = server_and_tool.partition("/")
    if not separator or not server_id or not tool:
        raise MockContractError(f"sealed MCP validation recipe {recipe!r} is incomplete")
    if expected_server_id and server_id != expected_server_id:
        raise MockContractError(f"sealed MCP server {server_id!r} does not match verifier server")
    target = _object(contract, "target", "Target")
    selectors = _strings(_object(target, "ownerSelectorRefs", "OwnerSelectorRefs"))
    if selectors and server_id not in selectors:
        raise MockContractError("sealed MCP target selector does not authorize recipe server")
    return server_id, tool


def _provider_operation(
    contract: dict[str, Any], bindings: list[dict[str, Any]], expected_server_id: str
) -> dict[str, Any]:
    allowed = _operation_fields(contract, "allowedOperationFields")
    required = _operation_fields(contract, "requiredOperationFields")
    if "kind" not in allowed:
        raise MockContractError("MCP verifier supports auxiliary operation wire rules only")

    operation: dict[str, Any] = {"kind": "mcp/tool_call"}
    if "bindingRefs" in allowed:
        operation["bindingRefs"] = _provider_binding_refs(contract, bindings)
    if "targetRefs" in required:
        target = _object(contract, "target", "Target") or {}
        targets = _unique(_strings(_object(target, "allowedTargetRefs", "AllowedTargetRefs")))
        if len(targets) != 1:
            raise MockContractError("provider-selectable MCP target must resolve to exactly one ref")
        operation["targetRefs"] = targets

    if "parameters" in allowed:
        server_id, tool = _mcp_recipe_from_sealed_authority(contract, bindings, expected_server_id)
        values = {"serverId": server_id, "tool": tool}
        names = _operation_parameter_names(contract)
        parameters = [
            {"name": name, "string": values[name]}
            for name in names
            if name in values
        ]
        if {parameter["name"] for parameter in parameters} != set(values):
            raise MockContractError("sealed MCP wire does not expose serverId/tool parameters")
        if parameters or "parameters" in required:
            operation["parameters"] = parameters
    return operation


def _current_evidence_refs(context: dict[str, Any], execution_tail: str, coverage: list[str]) -> list[str]:
    allowed = _unique(_strings(_object(context, "allowedAcceptedEvidenceRefs", "AllowedEvidenceRefs")))
    if allowed:
        return allowed
    if not execution_tail:
        return []
    try:
        tail = json.loads(execution_tail)
    except json.JSONDecodeError as error:
        raise MockContractError(f"invalid C4.execution-tail JSON: {error}") from error
    refs: list[str] = []
    expected_coverage = set(coverage)
    for evidence in _object(tail, "latestAcceptedEvidence", "AcceptedEvidence") or []:
        if not isinstance(evidence, dict):
            continue
        evidence_coverage = set(_strings(_object(evidence, "coverageWorkItemIds", "CoverageWorkItemIDs")))
        if expected_coverage and not expected_coverage.intersection(evidence_coverage):
            continue
        refs.extend(_strings(_object(evidence, "evidenceRefs", "EvidenceRefs")))
    return _unique(refs)


def decision_payload(user_content: str, expected_server_id: str) -> dict[str, Any]:
    authority, context, execution_tail = _current_authority(user_content)
    required_state = _object(context, "requiredState", "RequiredState")
    focus_id, coverage_ids, bindings = _current_focus(context)
    if required_state == "need_validation":
        contract = _operation_contract(authority, "mcp/tool_call")
        return {"operations": [_provider_operation(contract, bindings, expected_server_id)]}
    if required_state == "need_assessment":
        refs = _current_evidence_refs(context, execution_tail, coverage_ids)
        if not refs:
            raise MockContractError("C3/C4 has no current binding-matched evidence for assessment")
        return {
            "focusId": focus_id,
            "coverageWorkItemIds": coverage_ids,
            "disposition": "satisfied",
            "items": [
                {"coverageWorkItemId": coverage_id, "satisfied": True, "evidenceRefs": refs[:1]}
                for coverage_id in coverage_ids
            ],
            "summary": "MCP stdio invocation returned owner-attested tool evidence.",
            "evidenceRefs": refs[:1],
        }
    raise MockContractError(f"C3 current authority has unsupported requiredState {required_state!r}")


def _prompt(*sections: tuple[str, dict[str, Any]]) -> str:
    return "\n\n".join(f"### {name}\n{json.dumps(value, separators=(',', ':'))}" for name, value in sections)


def _authority(
    state: str,
    binding_refs: list[str] | None = None,
    provider_binding: bool = False,
) -> dict[str, Any]:
    recipe = "mcp/tool_call/mcp-test/repo.summary"
    # Selector-only MCP scope permits an optional targetRefs field without
    # providing a concrete target choice. A minimal provider document omits it.
    allowed_fields = ["kind", "targetRefs", "parameters"]
    required_fields = ["kind", "parameters"]
    if provider_binding:
        allowed_fields.insert(1, "bindingRefs")
        required_fields.insert(1, "bindingRefs")
    return {
        "outputContract": {"operationContracts": [{
            "allowedOperationFields": allowed_fields,
            "requiredOperationFields": required_fields,
            "kind": "mcp/tool_call", "bindingAuthorizations": [{
                "allowedBindingRefs": binding_refs or ["binding/cwi-test"],
            }],
            "target": {"ownerSelectorRefs": ["mcp-test"]},
            "parameters": [
                {"name": "serverId"}, {"name": "tool"},
                {"name": "uri"}, {"name": "resourceUri"}, {"name": "prompt"},
            ],
        }]},
        "context": {
            "workspaceId": "ws-test", "runId": "run-test", "requiredState": state,
            "focus": {"id": "focus-test", "coverageWorkItemIds": ["cwi-test"], "coverageEvidenceBindings": [{
                "id": "binding/cwi-test", "proofs": [{
                    "evidenceKind": "validation", "allowedOperationKinds": ["mcp/tool_call"],
                    "validationRecipeId": recipe,
                }],
            }]},
        },
    }


def self_test() -> None:
    order_manifest = {
        "Hash": "manifest-order", "DefinitionSeedHash": "seed-test",
        "CoverageItems": [{"ID": "cwi-first"}, {"ID": "cwi-test"}],
    }
    order = semantic_plan_payload(_prompt(("C3.semantic-authority", {
        "Manifest": order_manifest, "DefinitionSeed": {"Hash": "seed-test"},
        "Schema": {"properties": {
            "schemaVersion": {"const": "workorch.runtime_semantic_plan_document.v2"},
        }},
        "PlanStep": "coverage_order",
    })), "mcp-test")
    if order.get("coverageOrder") != ["cwi-first", "cwi-test"] or order.get("proposals") != []:
        raise AssertionError(f"MCP semantic order was not bounded: {order}")

    semantic_manifest = {
        "Hash": "manifest-test", "DefinitionSeedHash": "seed-test", "CoverageItems": [{"ID": "cwi-test"}],
        "ProofObligations": [{"CoverageWorkItemID": "cwi-test", "DeclarationRef": "definition/dodItem/dod-test"}],
        "OwnerCatalogs": [{
            "OwnerModuleID": "blocks/mcp", "SelectorRefs": ["mcp-test"],
            "ValidationRecipeRefs": ["mcp/tool_call/mcp-test/repo.summary"],
        }],
    }
    semantic = semantic_plan_payload(_prompt(("C3.semantic-authority", {
        "Manifest": semantic_manifest, "DefinitionSeed": {"Hash": "seed-test"},
        "Schema": {"properties": {
            "schemaVersion": {"const": "workorch.runtime_semantic_plan_document.v2"},
            "coverageOrder": {"items": {"enum": ["cwi-first", "cwi-test"]}},
        }},
        "PlanStep": "proof_batch", "BatchID": "batch-test", "BatchSequence": 1,
        "BatchCoverageWorkItemIDs": ["cwi-test"],
    })), "mcp-test")
    if "coverageOrder" in semantic or semantic.get("batchCoverageWorkItemIds") != ["cwi-test"] or semantic["proposals"][0].get("validationRecipeId") != "mcp/tool_call/mcp-test/repo.summary":
        raise AssertionError(f"MCP semantic plan lost owner recipe identity: {semantic}")
    if semantic["proposals"][0].get("declarationRef") != "definition/dodItem/dod-test":
        raise AssertionError(f"MCP semantic plan lost the sealed CWI declaration: {semantic}")

    validation = decision_payload(_prompt(("C3.runtime-authority", _authority("need_validation"))), "mcp-test")
    operation = validation["operations"][0]
    if set(operation) != {"kind", "parameters"}:
        raise AssertionError(f"MCP operation re-exposed locally-derived authority: {validation}")
    if operation.get("targetRefs") is not None or operation["parameters"][0].get("string") != "mcp-test":
        raise AssertionError(f"MCP operation did not preserve selector-only target contract: {validation}")
    if [item.get("name") for item in operation["parameters"]] != ["serverId", "tool"]:
        raise AssertionError(f"MCP operation invented input outside the sealed empty schema: {validation}")

    selectable = decision_payload(
        _prompt(("C3.runtime-authority", _authority("need_validation", provider_binding=True))),
        "mcp-test",
    )["operations"][0]
    if selectable.get("bindingRefs") != ["binding/cwi-test"]:
        raise AssertionError(f"MCP operation lost provider-selectable binding authority: {selectable}")

    assessment = decision_payload(
        _prompt(
            ("C3.runtime-authority", _authority("need_assessment")),
            ("C4.execution-tail", {"latestAcceptedEvidence": [{"coverageWorkItemIds": ["cwi-test"], "evidenceRefs": ["workorch://mcp"]}]}),
        ),
        "mcp-test",
    )
    if assessment["coverageWorkItemIds"] != ["cwi-test"]:
        raise AssertionError(f"assessment lost current coverage context: {assessment}")

    missing_binding = _authority("need_validation", ["binding/missing"], provider_binding=True)
    malformed = _prompt(("C3.runtime-authority", missing_binding))
    for content in ("", malformed):
        try:
            decision_payload(content, "mcp-test")
        except MockContractError:
            continue
        raise AssertionError(f"invalid C3 contract was accepted: {content}")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--self-test", action="store_true")
    args = parser.parse_args()
    if not args.self_test:
        parser.error("only --self-test is supported when invoked directly")
    self_test()
    print("verify_mcp_stdio_mock self-test passed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
