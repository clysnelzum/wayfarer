# Profile details extraction status

`internal/linkedin/scripts/profile_details.js` is an isolated DOM adapter for
third-party profile routes `/in/{slug}/details/{experience,education,skills,certifications,recommendations,projects}/`.
It recognizes the SDUI component-key suffixes observed in the rendered DOM and
extracts visible `entity-collection-item-*` rows with sanitized text and links.

Every response has `partial: true` and `completeness: "unknown"`. No stable
end-of-list indicator was verified. The extractor scrolls the workspace and
scrollable ancestors for at most 14 steps or 5.5 seconds, rescanning after each
wait and retaining deduplicated rows across virtualized unmounts. It caps output
at 200 rows and marks `load_incomplete: true` when no visible rows were found,
the budget ended while more content remained, or the output cap was reached.
A zero-row result is not interpreted as an empty list. Missing section markup
returns `null` instead of a fabricated result.
Rows and links are excluded when their computed style or any ancestor has
`display:none`, hidden/collapsed visibility, or zero opacity.

## Current integration boundary

The script is registered as `profile_details`; `Client.ProfileDetails` reads a
single section route and the HTTP endpoint exposes the generic row shape. The
generic rows are intentionally not merged into the normalized profile fields.
The adapter's `partial: true` is contractual even when rows are present because
no reliable terminal-list signal has been verified. Reaching the current
scroll-container bottom is not proof that LinkedIn has no more records.

The client uses the ordinary rendered-tab navigation and current auth/error
handling. The bounded scroll runs on the details route only; it does not click
controls or perform write actions.

The recommendations route was observed linked from one third-party profile and
its `RecommendationsDetails` SDUI suffix was verified. That page showed a
`LazyColumn` but no collection rows, so no records were inferred; it returns an
incomplete partial result until recognizable rows render. No details links for
languages, volunteering, or publications were found on the inspected profiles,
so those routes remain unsupported.

A second third-party profile linked to `/details/projects/`. Its rendered page
mounted `ProjectsDetails` with five visible leaf
`entity-collection-item-*` rows, all with nonempty rendered text. The existing
generic row selector matched all five rows and found two visible links; sanitized
fixtures cover the same observed suffix and row component shape. The live page
also had a `LazyColumn` and scrollable `main#workspace`; this confirms row
extraction, not list completeness. No company files or company details routes
were changed.
