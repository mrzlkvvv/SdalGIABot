# Agent instructions

## Workflow and approval

- Before starting any task, read `AGENTS.md`, `SPEC.md`, and the relevant documentation in `docs/`. Inspect the existing implementation and verify technical assumptions against official documentation.
- Describe all planned changes before implementation. Proceed without further confirmation only if the task is unambiguous and no decision requires approval. Announce any changes to the plan before implementing them.
- If a requirement is missing, ambiguous, or contradictory, stop all work and ask the project owner. Report discrepancies between instructions, documentation, and code, and ask which behavior is intended. Do not resolve them independently.
- Obtain explicit approval for architecture, module organization, design patterns, library and dependency choices, Docker images, technology versions, and engineering trade-offs. Function and variable naming does not require approval.
- Challenge questionable decisions constructively: explain risks, alternatives, and their trade-offs, and recommend an approach without imposing it.
- Stay within the approved task scope. Do not fix unrelated bugs or perform unrelated refactoring; report discovered issues immediately after completing the task.

## Architecture and engineering principles

- Use a modular architecture with pragmatic Ports and Adapters. Keep business logic independent of messengers, result providers, and storage implementations. Design for additional messengers and providers from the outset.
- Follow KISS, DRY, SOLID, and YAGNI. Avoid unnecessary layers and abstractions. Any departure from these principles requires approval.
- Prioritize simplicity and performance. Discuss trade-offs between these and other quality attributes with the owner before choosing an approach.
- Obtain approval before adding any dependency or changing dependency versions.

## Code quality

- A task is complete only when all code within its scope is production-ready. Simplified experiments and prototypes are allowed to validate hypotheses, but must be replaced with production-ready implementations before completion.
- Avoid magic numbers, hard-coded values that should be configurable, unnecessary global state, and unjustified abstractions. Comment on non-obvious decisions rather than restating the code.
- Handle recoverable errors explicitly using `Result`, `Option`, and `?` where appropriate.
- Use `unwrap()` only in tests and temporary prototypes. Use `expect()` in tests, prototypes, or when an invariant guarantees success; explain the invariant in production code.
- Explicit `panic!()` in production code and any use of `unsafe` require approval. Document every `unsafe` block with a `SAFETY` comment explaining its guarantees.
- Avoid unnecessary `clone()` calls, especially when used merely to work around the borrow checker.
- Suppressing linter warnings (e.g. `#[allow(...)]`) requires approval.
- Do not leave temporary stubs, `TODO`, `FIXME`, `todo!()`, or `unimplemented!()` in completed work. Breaking changes are allowed; backward compatibility is not required by default.

## Testing and verification

- Add tests for critical functionality and bug fixes. Propose the appropriate test types and obtain approval before implementing them. No minimum coverage percentage is required.
- Use mocks for external integrations in tests. Never use live providers or real personal data.
- Before completing a code task, run the project linter and existing test suite. Report failed or skipped checks and their reasons; do not claim unverified work is complete.

## Security and environment

- Never expose personal data, registration codes, tokens, passwords, or other secrets in logs, test fixtures, or documentation. Use synthetic test data.
- Do not access production secret files or production credentials. Local development secret files may be accessed when needed without disclosing their contents.
- Obtain approval before making real requests to external services, executing database migrations, deleting database data, or recreating the local environment. Use available official documentation; obtain approval if accessing it requires an external request.
- Installing tools requires approval. Starting containers and modifying the development environment are allowed without approval, subject to the restrictions above.

## Documentation

- Write agent-facing materials in English and human-facing materials, including communication with the owner, in Russian.
- Keep relevant documentation synchronized with code changes. Record significant architectural decisions in ADRs under `docs/`.
- Maintain the existing task list: add relevant tasks and mark completed ones without additional approval. Changes to `AGENTS.md` require explicit confirmation from the owner.

## Git and repository operations

- Creating branches, committing, and pushing are allowed without separate approval. Follow Conventional Commits and keep each commit focused on one feature or one coherent conceptual change.
- Obtain approval before deleting, moving, or renaming existing files, or performing destructive operations such as `git reset --hard`, `git clean`, force-pushing, or reverting the owner's changes.

## Completion report

- Summarize the changes, verification results, known problems (including unrelated issues discovered during the task), and recommendations in Russian.
- Further improvements may be proposed but must not be implemented outside the approved scope.
