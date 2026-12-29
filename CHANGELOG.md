# Changelog

## Unreleased

### New: `report export-log`

- `wcl-cli report export-log <code>` rebuilds a WoWCombatLog text file from a report. It exports every fight, or the ones passed with `--fight`.
- Realm IDs in player GUIDs come from the API. Timestamps use this machine's time zone unless `--utc-offset` is set.
- Floor markers placed or removed during a fight are exported. Warcraft Logs does not keep markers set between fights.
- An existing file is kept unless `--force` is set. A failed export leaves no partial file.
- The summary lists event types the command could not convert (`unmapped_events`) and realms it could not resolve (`unknown_realms`).

### Fixes: rankings and live output

- `rankings encounter --class` and `--spec` accept spaced names such as `"Death Knight"` and `"Beast Mastery"`, as well as `DeathKnight` and `BeastMastery`.
- When the API puts an error inside a result field, for example `{"error":"Tank HPS ranks not supported for this zone."}`, the command fails with exit code 5. It no longer prints the error as data with exit code 0. This applies to every typed command, including rankings, character, and report queries.
- Typed commands that fetch from the API now set `meta.source` to `live` in the `--agent` envelope. Before, `rankings encounter`, `report fights`, `report parses`, `report progress`, `guild reports`, `points status`, `ratelimit`, and others set it to `local`. Reads from the local store still set `local`.
- `rankings encounter --metric playerscore` drops the `amount` field from each entry. For this metric the API sends an internal sort value (about -480000000) as `amount`. The real value is `score`. Other metrics are unchanged.

### Feedback: GitHub issue sink

- `wcl-cli feedback` gains an opt-in GitHub sink: set `WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO=owner/repo` and a token (`WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN`, `GITHUB_TOKEN`, or `GH_TOKEN`) and, under the existing `--send` / `WARCRAFT_LOGS_FEEDBACK_AUTO_SEND=true` gate, each feedback entry is filed as a GitHub issue labeled `agent-feedback`. The local `feedback.jsonl` write still happens first; delivery failures warn instead of erroring. `agent-context`'s `feedback_endpoint_configured` now also reports true when the GitHub sink is configured.

### Renamed to `wcl-cli` (breaking)

- The CLI and MCP binaries are renamed to `wcl-cli` / `wcl-mcp` (previously a longer, press-branded pair of names).
- The Go module is `github.com/andngu/wcl-cli`; all internal import paths follow.
- The default config and store directory is derived from the CLI name and now resolves to `~/.config/wcl-cli/` (and the equivalent data/state/cache dirs). Existing configuration and local state under the previous layout is not migrated automatically — move it (or re-run `auth login`) after upgrading.
- The verify-mode environment variables are renamed to `WCL_VERIFY`, `WCL_VERIFY_LIVE_HTTP`, and `WCL_DOGFOOD`.
