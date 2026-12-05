# Validation Proof Composition

Status: normative

Type: core-contract

Last Verified: 2026-12-05

`validation/input-consistency/v3` is an opt-in composition review protocol. It preserves every original criterion and
source-obligation declaration. It does not turn a lineage guard into ordinary behavioral evidence or open implementation-work
availability by itself.

An explicitly source-mapped execution guard follows [Cross-Source Execution Proof](cross-source-execution-proof.md).
Its original source is sealed by exact user confirmation; the consumer's ordinary proof is not redirected to that source.

The Definition compiler binds the exact CWI's Profile-declared `RuntimeLineageAssertion` values into its validation requirement.
The validation owner copies those declarations into a v3 input-review subject together with complete input bytes and native
check mappings. The requirement hash, subject hash, catalog, semantic manifest and report bind the complete declarations.
Consumers must reverse-check them against the original Definition; a self-consistent substituted hash is insufficient.
V1/V2 subjects and reports cannot carry the composition extension; absent extensions retain their existing identities.

Each v3 obligation retains an exact excerpt of the original criterion and declares `proofConsumerRefs` as an unordered set of unique exact references. The reserved
`validation_input` consumer means actual assertions in the supplied validation inputs. The optional `definition_assessment`
consumer assigns evaluative necessity/minimality/Goal-relevance duties to the existing independent Definition assessment.
Other references must identify exact lineage rules in the same sealed CWI. Assessment cannot replace executable behavior,
ordinary validation or the declared lineage duties; native input does not reconstruct owner receipts or self-certify minimality. Every check's mapping must include `validation_input` and every declared rule; excerpts
must still cover all non-whitespace original criterion characters. These structural checks prove provenance and completeness,
not natural-language entailment: the independent reviewer must explain how the named consumers jointly cover each obligation.
The report validator rejects empty sets, duplicates, foreign references and incomplete per-check unions, but imposes no lexicographic output order. It preserves the original array order and report bytes in hashing, cloning and reload; acceptance of an unordered set neither repairs a report nor changes a negative finding.
Missing or contradictory coverage is conflict; genuinely unavailable facts remain inconclusive. Comments, README claims,
future receipts, rule names, or a review's consistent conclusion are not execution evidence.

The provider input projects `allowedProofConsumerRefs` (including the optional assessment consumer) alongside the owner-computed canonical `requiredProofConsumerRefs` for each exact v3 review
subject. It is the complete required union for every check, not a set of alternative consumers or an assertion that they have
executed. The strict report validator still independently derives and checks that union from the sealed declarations.
V1/V2 provider subjects omit this projection. A proof batch with multiple selectable recipes receives the instructions for
every visible protocol and declared scope/diagnostic extension, once per extension; the selected exact recipe/subject determines
which fields apply. Catalog traversal order cannot choose a different interpretation. Complete input projections and output
instructions remain protected C3 context and are compared with their full owner preimages before provider submission.

SM-3 persists the complete bounded report through the existing semantic request/correction transaction. SM-2 seals only after
the existing consistency and owner-feasibility gates. Ordinary all-of validation and assessment remain mandatory; execution
lineage guards independently consume original completed work/repair/owner receipts at the assessment evidence cutoff.
`post_terminal_delivery` declarations only describe the future delivery consumer during review: SM-4 evaluates immutable
material plus ordered Result/Workspace/Run ACKs after terminal, never fabricates future ACKs or adds execution credit.
SM-1 and owner boundaries are unchanged. There is no new ledger, transition, budget, cross-owner writer or waiver.
The versioned [Terminal Material Proof](terminal-material-proof.md) contract also checks exact source-bound original receipts
and complete formal Result indexes after material generation; it does not treat a receipt as final repository bytes.

Protocol selection is activation-sealed. Input/rule changes invalidate the subject and report; fresh-load replays the same
identities, never upgrades V1/V2 archives. Protocol-specific schema, inputs, declarations and instructions belong in C3, not
C0-C2. Unsupported protocol/adapter combinations fail closed before owner execution or provider submission.

The current Shell producer supports v3 only with the explicitly sealed
`shell/project-native-validation/v6` or explicitly opted-in `/v7` or `/v8` project-conjunction adapter. Its four actual all-of stages, exact native mappings,
source-integrity checks, output retention and single operation deadline are unchanged. Review does not substitute for any
stage. New built-in software-dev activations select v3 with the /v8 adapter. This selection does not authorize input rewriting,
work or repair by itself; those permissions require their separate sealed Profile and owner contracts. Existing seals remain unchanged.

The optional `validation/diagnostic-source-review/v1` extension is declared by the validation owner on a v3 input subject,
not inferred from recipe names or failure text. `DiagnosticSources` seals every bounded native source's opaque exact
`SourceRef + NativeCaseRef + InputTargetRef`, along with complete input bytes and original requirement/native mappings in the
subject hash. Every source requires a separate report (`sourceRef`, `conclusion`, `reason`, exact `inputTargetRefs`), independently
judging compatibility with the unchanged Goal/DoD; another CWI's consistent check cannot supply that finding. Ordinary original
checks, full textual obligation coverage and typed consumers remain mandatory AND. Missing, duplicate, unknown, conflicting,
unreviewed or drifted sources block seal; neither inventory nor review supplies behavior, repair authority or credit.

Only this explicit extension selects its finite envelope: 64 input files / 256 KiB, 64 native sources, 64 KiB complete report.
Legacy subjects retain 16 files / 64 KiB / 32 KiB reports; no truncation, capacity fallback or archive upgrade is permitted.
Native identity grammar, input/implementation roles and actual per-source execution belong to the capability owner. Mutable
delivery implementation is not silently turned into immutable review input; its current actual bytes are proved independently
by execution/read dependencies. Missing external harness/fixture context remains inconclusive. Source findings and complete
declarations enter C3/schema/strict decoder, subject/report hashes, detached clones and same-version reload; C0-C2 do not change.

Source-specific diagnostic stages retain the selected observation protocol, complete original stage/output identities and
independently attributed target sets through receipt publication. Rejected-receipt admission and fresh-load reverse-check
every opaque source against the original sealed owner binding and every target against its original owner scope; the aggregate
source-diagnostic behavior set must equal the independently attributed union. The original failed stage retains its complete
`FailedSourceRefs`; repair additionally requires that entire set to equal the independently observed source union.
Unique sources, complete execution of every originally failed case, unchanged source versions and ordered origins are mandatory.
The independent outcome may pass, change assertion values/cases, or exactly reproduce the failure; `DiagnosticReproduction`
records `not_reproduced`, `changed_assertions`, or `exact_failure` without replacing the original FAIL. This is a relation
between observations, not causal attribution. Every source still requires real bounded implementation behavior; coverage alone
neither proves a cause nor grants write permission. All JSON test stages, including the exact behavior stage, use this same
source-bound diagnostic ingress. Repair authority additionally requires every original stage's stdout/stderr to have a
durable owner reference; omission or an absent storage declaration blocks it. These facts cannot make an incomplete conjunction
complete, borrow another source's behavior, or upgrade legacy rejected-stage histories into diagnostic authority.
The original sealed binding selects this gate even if optional per-source fields are erased. A structured failure's exact
repair candidates must equal the independently attributed union; deleting the observation, conjunction or entire union
cannot preserve repair authority. Unobserved failures may still be retained without a repair-authorizing observation.
Ordinary behavior observed before a later failed deadline/storage boundary may remain in a noncomplete rejected conjunction;
without source attribution it cannot supply a structured repair observation or any acceptance credit.
If an earlier failed source was independently attributed but a later source is unobserved, its real stage/behavior facts and
their exact union remain historical rejected evidence. This partial union does not stand in for the missing source and does
not authorize repair; the owner must still withhold the structured repair diagnostic and all acceptance credit.
Publication failure after actual attribution preserves the original source/behavior, output byte/hash identity, already saved
streams and explicit omission reasons. It is rejected history only, not complete diagnostic storage or repair authority;
reloading the original receipt cannot turn that history into a repair-authorizing failure observation.

Diagnostic-source uncertainty shares at most one information resolution per original Run/CWI, using the original sealed
information-retirement history rather than a new counter. Source names, paths, bytes, native/catalog versions or restart cannot
reset it; it cannot be laundered into an original check's new question. Conflict remains known conflict, never a coverage-only
omission or governance waiver. SM-3 persists the report; SM-2 seals only after consistency and owner feasibility; SM-4 recovers
from the aggregate and original receipts; SM-1 and all effect/repair/operation budgets remain unchanged.

An execution repair rule may explicitly seal `RepairHistoryContractRef=runtime/confirmed-binding-repair-proof/v1`.
This independent consumer reverse-checks same-ordinary-binding rejected validation, the original confirmed owner repair
commitment/admission, exact Profile route, unique confirmation, complete changed durable owner receipts and execution fences,
then strictly later exact independently-reviewed ordinary validation. Mutation facts retain empty CWI credit and their original
ledger; neither an accepted behavior receipt nor a rejected validation is promoted to ordinary acceptance proof. Missing,
duplicate, stale, source drift or invalid budget blocks. Absent extension retains the original retired/reopen consumer and hash.
Any later rejected validation for that exact ordinary binding blocks the proof at the original assessment cutoff, including
rejected facts with empty CWI credit. A later rejection naming the same CWI also blocks; unrelated sources and evidence after
the cutoff cannot change this historical judgment. Original rejection facts are never rewritten to infer acceptance credit.
This pure consumer adds no SM transition, ledger, budget or effect replay; SM-2 consumes it only as an additional AND.
The ordinary existing-owner finite target scope is an authorization set, not an all-target execution requirement. Fresh
validation must still match the exact sealed operation/binding and ordinary recipe/native all-of proof. Explicit prospective
target members, if declared, remain collectively mandatory; an empty accepted validation set never satisfies the consumer.

Requirements compiled with nonempty lineage declarations bind the full declarations in their content identity. Old
guard-bearing archives without this preimage are not backfilled, rehashed or upgraded during recovery; a compiler/preimage
mismatch remains an explicit contract rejection. Requirements without declarations retain their original JSON/hash.

At a new input-review transaction, the validation owner may declare `ExecutionPlan` using the same stage/selector compiler as
execution. It binds the complete ordered stage identities, command arguments, declared instrumentation, required-check mapping
and original recipe deadline into the subject hash. C3 and its integrity gate preserve that exact detached method; the
independent review judges nested execution against all original obligations. This is neither execution evidence nor a duration
guarantee. Default duration remains unspecified when the recipe does not declare it; a plan cannot invent a separate deadline.
Frozen requests, same-contract correction and recovery keep the original declared method. New observations, File confirmation,
fresh ordinary all-of, independent assessment and ordered Result/Workspace/Run acknowledgements remain distinct duties.
