---
trigger: glob
globs: **/*.ts
---

# TypeScript Coding Rules

Follow these guidelines alongside `.agents/rules/comment-guideline.md`, `.agents/rules/explicit-limits-rule.md`, and `.agents/skills/backward_compatibility_policy/SKILL.md` when authoring or editing TypeScript code in KHI.

## General TypeScript Guidelines

- **Comments & TSDoc**: Follow `comment-guideline.md` for public types, functions, and methods. Keep TSDoc (`/** ... */`) and inline comments aligned with current reactivity (`signal()` / `input()` vs RxJS), timestamp units (`bigint` nanoseconds vs `*Ms`), nullability, and error/fallback behavior.
- **Identifier Naming**: Choose domain-descriptive names matching exact unit, boolean polarity, mutability, and side effects. Reserve short names for narrow local idioms (`i`/`j` in tiny loops, `el`/`ev` in one-line DOM callbacks, `x`/`y`/`w`/`h` in 2D canvas geometry).
- **Types & Style**:
  - Pair each `A.ts` file with `A.spec.ts`, keeping unit specs for `A.ts` together rather than splitting scenario-named spec files.
  - Use explicit TypeScript types (`unknown` with type narrowing for dynamic payloads) and name interfaces directly after their domain concept using plain nouns (`TimelineModel`, `UserProfile`) rather than `I`-prefixed names.
  - Mark fields `readonly` wherever possible.
  - Prefer `enum` over unions of string literal types, and define named `interface` types for production object shapes rather than inline `{ ... }` object literal types.
  - Import and reference named types directly (for example, `Severity` rather than indexed-access lookups such as `LogEntry['severity']`) using absolute imports from the project base path (e.g., `src/app/...`).
  - Default timestamps to `bigint` in nanoseconds (ns), appending the unit suffix for any other unit (e.g., `timestampMs`).
  - Prefix private fields with `_` solely when a matching getter or setter exists.
- **Monorepo Contracts**: Update all internal callers directly when changing TypeScript signatures or types (`backward-compatibility-policy`).

## Verification and Triage Gate

- Run `make format-web`, `make lint-web`, `make test-web`, and `make build-storybook` before asking the user to verify (launch long-running checks in parallel when helpful).
- Run `make qa-fast QA_LANG=ts` and `make qa-slow QA_LANG=ts` (adding `USE_CONTAINER=true` when Chrome lives inside the builder container; `CODEQUALITY_DECISIONS=true` and `CODEQUALITY_SIMILARITY=true` are optional).
- **Triage Read Gate**: Whenever `make qa-*`, `make pre-commit`, `make pre-push`, or `codequality` reports any finding or advisory, read `.agents/skills/codequality_triage/SKILL.md` and the manual for each reported rule at `.agents/skills/codequality_triage/references/<check_id>.md` before editing code, retaining an advisory, or replying to a PR report.

## TypeScript Unit Testing Practices (`*.spec.ts`)

1. **Spec Explanation Comments**: Place a concise `// ... .` comment immediately above each `it(...)` block explaining the scenario and expected behavior, ensuring setup, trigger, and `expect(...)` genuinely verify it.
2. **Linear Arrange, Act, Assert (AAA)**: Separate Arrange, Act, and Assert with blank lines (reserving comments for non-obvious setup or invariants), test one behavior per `it(...)`, and declare literal expected values directly instead of mirroring production logic (copying formulas, branches, or formatting), writing tautological/constant-echo assertions, or copying logic-free static declarations/registration lists verbatim (prefer structural invariants or documented external wire/API contracts; if a mirror test would only exist to raise coverage, omit it rather than adding a mirror test).
3. **Callbacks and Subscriptions**: Record emitted values in Arrange (or attach `jasmine.createSpy(...)`), trigger in Act, and assert the recorded results in Assert so an unfired callback fails the spec visibly.
4. **Preserving Pre-Existing Specs**: When modifying existing `*.spec.ts` files from `main`, keep pre-existing specs and assertions intact — deleting a pre-existing spec or narrowing an assertion carries high regression risk, so pause and ask the user first if a retired contract requires removing or narrowing one.

```ts
// Emits the dragged time range once when the pointer drag completes on the ruler.
it('emits selected time range on pointer up', () => {
  const emittedRanges: TimeRangeNs[] = [];
  component.timeRangeSelected.subscribe((range) => emittedRanges.push(range));

  triggerRangeDrag(fixture, 100, 200);

  expect(emittedRanges).toEqual([{ startNs: 100n, endNs: 200n }]);
});
```

## Angular Guidelines

- Use Angular signals (`signal()`, `computed()`) for component state and signal I/O (`input()` / `input.required()`, `output()`, `model()`) in place of legacy RxJS state or `@Input`/`@Output` decorators.
- Place component templates and styles in separate `.html` and `.scss` files referenced via `templateUrl` and `styleUrl`.
- Import `KHIIconRegistrationModule` when a component uses `MatIconModule`.
- To expose an enum type to the template, declare `protected readonly` before other fields, methods, or the constructor.

## Smart-Dumb Component Architecture

Organize each feature or complex component as follows:

```text
foo/
  components/           # Dumb components (UI rendering and event emission only)
    foo-layout.component(.ts|.scss|.html|.spec.ts|.stories.ts)
    bar.component(.ts|.scss|.html|.spec.ts|.stories.ts)
  types/                # Feature-local types and ViewModels
  foo-smart.component(.ts|.scss|.html)
```

1. **Smart Components**:
   - Manage state and data fetching using Angular Services.
   - Compose their templates exclusively from layout components, and scope their styles to `:host { display: contents }`.
2. **Dumb Components**:
   - Render UI and propagate events exclusively via `input()`, `model()`, and `output()`, keeping Angular Services in Smart components so Dumb components stay reusable and Storybook-testable.
   - Include a `*.stories.ts` file to verify visual states independently.
   - Name dumb components semantically after their UI domain (e.g., `user-profile`, `data-table`) using plain domain names rather than `-dumb` or `-ui` suffixes.
3. **Layout Components**:
   - Dumb components responsible for structural layout of other dumb components and standard HTML elements.
