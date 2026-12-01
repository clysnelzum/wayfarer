# Profile Details Subroutes Research

## Scope and Method

- Read-only manual inspection using Chrome DevTools MCP, using already open tab 1. Temporarily navigated to a public profile and to `details/experience/`, `details/education/`, `details/skills/`, and `details/certifications/`; upon finishing, the tab returned to `/feed/foryou/`.
- Reviewed route, DOM structure, and SDUI component names exclusively. Neither names, profile text, account identifiers, nor other personal data were copied or documented.
- The inspection corresponds to an authenticated session and a single public page; it does not prove availability for visitors without a session nor that all sections loaded completely.

## Verifiable Finding

Subroutes respond with a `<main>` and mount SDUI components with suffixes distinct from those of the main page:

| Inspected Route | Observed `componentkey` suffix |
| --- | --- |
| `/details/experience/` | `ExperienceDetailsSection` |
| `/details/education/` | `EducationDetailsSection` |
| `/details/skills/` | `SkillDetails` |
| `/details/certifications/` | `CertificationDetailsLevel` |

In `internal/linkedin/scripts/profile.js`, main profile section selection looks for suffixes such as `ExperienceTopLevelSection`, `EducationTopLevelSection`, `Skills`, and `CertificationTopLevel` (lines 442, 579, 649, and 609). Therefore, the DOM observed in the subroutes does not match those selectors; this is a concrete structural difference that could prevent section extraction when the extractor runs directly on a subroute.

In the certifications page, a `LazyColumn` container was also observed; it was not affirmed to contain records, nor was its text inspected.

## Limits

- LinkedIn recorded blocked resources and loading errors (including React/CSP errors on some navigations). The inspection does not allow concluding that subroutes were fully hydrated nor validating item selectors.
- No changes were made to LinkedIn. Extractor adaptation was not implemented: complete DOM tests and confirmation of loading semantics for these pages are lacking.
