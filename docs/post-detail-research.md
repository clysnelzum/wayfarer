# Research: LinkedIn Public Post Detail

## Scope and Result

Read-only inspection in Chrome DevTools MCP, using exclusively existing tab 1. Navigation was performed from the already open page to `/feed/`; no additional tabs were opened, and no reaction, comment, share, follow, or other action controls were used. Upon completion, the tab remained on the feed.

A `/feed/update/...` permalink for a feed post was not obtained. Therefore, individual post details and their internal DOM selectors remain unvalidated; a positive response on that endpoint must not be inferred from this session.

## Observed DOM in the Feed

- The page exposes a main region labeled as main content.
- Entries appear under accessible headings "Feed post".
- In the observed card, the author/profile link, post text, timestamp, media, and controls are represented as separate nodes.
- Reaction, comment, and share controls appear as accessible buttons; they were not activated.
- DOM search for `a[href*="/feed/update/"]` links in the visible document returned no results. Author links pointed to profiles, and action or media links did not provide the post permalink.
- The page structure is a dynamic application, and the accessibility snapshot does not expose the complete container or its attributes/URN; the session did not establish a stable CSS selector for a card or permalink.

## Viability and Limits

It is viable to investigate a public detail if a concrete and accessible public link is obtained from the card, but this inspection does not demonstrate that navigating directly to `/feed/update/...` is sufficient to obtain content without authentication, nor that the DOM or attribute names are stable. No identifier was fabricated, nor was any internal API queried.

The observed interface was authenticated and personalized. Product research must limit any reading to third-party public content; exclude private data, own account information, and private LinkedIn surfaces. The initial page was the account's job records; its content was not used in this analysis.

## Recommended Read-Only Tests

Given a explicitly provided test public permalink:

1. Open it in the same permitted tab and check the final URL, access status, and visible content.
2. Sanitize and record the accessibility tree, card structure, and semantic attributes (e.g., `article`, `time`, profile links, and text), without saving names, post text, or personal identifiers.
3. Check behavior for signed-out/unauthenticated session, deleted/inaccessible post, and malformed URL.
4. Verify that an extraction test only reads visible text and metadata, and does not activate social controls or collect own-account data.
5. Treat selectors and DOM as volatile; use contract tests with anonymized fixtures, not identifiers or personal HTML from a real account.
