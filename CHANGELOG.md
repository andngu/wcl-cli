# Changelog

## Unreleased

### Renamed to `wcl-cli` (breaking)

- The CLI and MCP binaries are renamed to `wcl-cli` / `wcl-mcp` (previously a longer, press-branded pair of names).
- The Go module is `github.com/andngu/wcl-cli`; all internal import paths follow.
- The default config and store directory is derived from the CLI name and now resolves to `~/.config/wcl-cli/` (and the equivalent data/state/cache dirs). Existing configuration and local state under the previous layout is not migrated automatically — move it (or re-run `auth login`) after upgrading.
- The verify-mode environment variables are renamed to `WCL_VERIFY`, `WCL_VERIFY_LIVE_HTTP`, and `WCL_DOGFOOD`.
