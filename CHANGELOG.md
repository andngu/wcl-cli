# Changelog

## Unreleased

### Feedback: GitHub issue sink

- `wcl-cli feedback` gains an opt-in GitHub sink: set `WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO=owner/repo` and a token (`WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN`, `GITHUB_TOKEN`, or `GH_TOKEN`) and, under the existing `--send` / `WARCRAFT_LOGS_FEEDBACK_AUTO_SEND=true` gate, each feedback entry is filed as a GitHub issue labeled `agent-feedback`. The local `feedback.jsonl` write still happens first; delivery failures warn instead of erroring. `agent-context`'s `feedback_endpoint_configured` now also reports true when the GitHub sink is configured.

### Renamed to `wcl-cli` (breaking)

- The CLI and MCP binaries are renamed to `wcl-cli` / `wcl-mcp` (previously a longer, press-branded pair of names).
- The Go module is `github.com/andngu/wcl-cli`; all internal import paths follow.
- The default config and store directory is derived from the CLI name and now resolves to `~/.config/wcl-cli/` (and the equivalent data/state/cache dirs). Existing configuration and local state under the previous layout is not migrated automatically — move it (or re-run `auth login`) after upgrading.
- The verify-mode environment variables are renamed to `WCL_VERIFY`, `WCL_VERIFY_LIVE_HTTP`, and `WCL_DOGFOOD`.
