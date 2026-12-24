# Docs

- README.md (EN) / README.ja.md (JA): only what Collie is, how to try it, and links. Don't add feature details there.
- Details live in `docs/<topic>.md` + `docs/<topic>.ja.md`. Change both languages together.
- Write only what the code, `collie --help`, `mise tasks` or the UI can't tell you: steps to run, gotchas, and guarantees (security, sharing, billing). No flag tables, file layouts or implementation details.
- A change to user-visible behavior updates the matching doc in the same commit.
- A change users notice also adds its release notes in the same pull request: `docs/releases/next/<change>.md` + `.ja.md`, a short list of what they can now do (how: “Release notes” in docs/releasing.md). Never edit `docs/releases/v*.md` for it: those are collected when tagging.

# User manual

- `docs/manual/<chapter>.md` + `.ja.md`: for people new to Collie, read in order. Tasks as numbered steps with the UI's own labels in bold, and the why behind them in plain words (`> [!NOTE]` "How it works" / 「しくみ」). Link to the topic docs for exact behavior and edge cases instead of repeating them.
- `docs/manual/README.md` (+ `.ja.md`) is the contents: Help in Collie and the docs site take the chapters' order from it, and every chapter must be listed there.
- The same pages are shown in Collie under Help, published on GitHub Pages (`mise run site`, `.github/workflows/pages.yml`), and handed to the Home agent as its `collie-help` skill. So: relative links only, images only from `docs/manual/images/` (`mise run manual-shots` re-shoots them), no raw HTML.
- A change to what users see or do updates the manual chapter that walks through it, as well as the topic doc.
- Diagrams: one script per diagram in `tools/diagrams/manual/<name>.mjs` (both languages from it; API in `tools/diagrams/lib.mjs`), drawn into `docs/manual/images/<name>.svg` + `.ja.svg` by `mise run diagrams`; `mise run test` fails when an image isn't what its script draws. Phone first (about 360 wide), one idea each, in the UI's own words. Help puts them into the page in the theme's colors. The alt text says in full what the diagram shows ("Diagram: …" / 「図: …」): Home reads only the Markdown.
- Don't write a contents list into a page: Help and the docs site list a page's sections at its top.

# Checks on GitHub

- When our own Mac took a check over (`.github/workflows/our-mac.yml`), GitHub's job for it ("Go tests on macOS", "Build the Mac app") is cancelled. `gh pr checks` prints that as `fail`, and GitHub marks the commit red. What counts then is the job "… on our own Mac" of **Our own Mac**. If that is there and passed, the commit passed on a Mac: don't run the cancelled one again.
