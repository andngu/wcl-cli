# Warcraft Logs CLI

**Every Warcraft Logs v2 query as a typed command, plus a points-budget ledger and parse history no other tool has.**

The v2 API is powerful but GraphQL-gated and metered by hourly points. This CLI turns the core workflows — character parses, report analysis, encounter leaderboards, guild views — into one-line commands with automatic OAuth handling, and adds a local points ledger, parse-history trends, and an offline reference cache the hosted API cannot offer.

## Install

The recommended path installs the `wcl-cli` binary. The CLI needs no Node runtime — it is a single Go binary:

```bash
go install ./cmd/wcl-cli
```

Or build it from the source tree with the Makefile (produces `bin/wcl-cli`):

```bash
make build
```

If you want the binary available as a bare command, `go install ./cmd/wcl-cli` writes it to `$GOPATH/bin` (default `$HOME/go/bin`) — add that directory to `$PATH` if it isn't already.

### Pre-built binary

Build the binary and copy it onto your `$PATH`, or `make build` to produce `bin/wcl-cli`. Pre-built release binaries (plus the `wcl-mcp` MCP server under `bin/`) will ship with the first tagged release; until then, install from source with `go install ./cmd/wcl-cli` as above.

## Use from other projects (single source of truth)

This repo stays the only place you edit the CLI and `SKILL.md`. Other projects consume it through symlinks, so fixes here propagate everywhere without any sync step.

**Binary via symlink** — `go install` copies the binary and goes stale. Instead, symlink it into your `$PATH`:

```bash
make build
ln -sn "$(pwd)/bin/wcl-cli" ~/.local/bin/wcl-cli
```

After any change, `make build` here updates every consumer instantly. (`~/.local/bin` must be on your `$PATH`.)

**Agent skill via symlink** — symlink the repo into your agent harness's user-level skills root so every project discovers it:

```bash
ln -sn "$(pwd)" ~/.claude/skills/warcraft-logs
```

The skill name comes from the `SKILL.md` frontmatter (`wcl-warcraft-logs`), not the directory name. Skill discovery follows symlinks and happens at agent-session startup, so already-open sessions won't see a change. For per-project scoping, use `<project>/.claude/skills/` instead of the user-level root.

**Close the feedback loop from any project** — with the GitHub sink configured in your shell profile, CLI friction hit in *any* consuming project files a scoped `agent-feedback` issue back on this repo:

```bash
export WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO=<owner>/<repo>
export WARCRAFT_LOGS_FEEDBACK_AUTO_SEND=true
export WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN=<token with issues:write>
```

See the scope contract in `SKILL.md`'s Agent Feedback section: CLI friction only, no identifiers.

Local state (learn store, points ledger, feedback ledger) is user-level, so learnings compound across every consuming project automatically.

This CLI ships an [MCPB](https://github.com/modelcontextprotocol/mcpb) bundle — Claude Desktop's standard format for one-click MCP extension installs (no JSON config required). The `.mcpb` bundle will be published with the first tagged release; until then, install the MCP server from source and configure it manually with the snippet below.

<details>
<summary>Manual JSON config (advanced)</summary>

If you can't use the MCPB bundle (older Claude Desktop, unsupported platform), install the MCP binary and configure it manually.


```bash
go install ./cmd/wcl-mcp
```

Add to your Claude Desktop config (`~/Library/Application Support/Claude/claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "warcraft-logs": {
      "command": "wcl-mcp",
      "env": {
        "WARCRAFT_LOGS_CLIENT_ID": "<your-client-id>",
        "WARCRAFT_LOGS_CLIENT_SECRET": "<your-client-secret>"
      }
    }
  }
}
```

</details>

## Authentication

Create a (free) API client at https://www.warcraftlogs.com/api/clients, then export WARCRAFT_LOGS_CLIENT_ID and WARCRAFT_LOGS_CLIENT_SECRET. The CLI exchanges them for a bearer token via the OAuth2 client-credentials flow automatically and caches it until expiry — you never handle tokens directly. This covers all public data (reports, characters, guilds, rankings); private-report access via the user flow is not part of this CLI.

## Quick Start

```bash
# Verify config, credentials, and API reachability before anything else
wcl-cli doctor --dry-run

# Cache zone/encounter reference data locally so ID lookups stop costing API points
wcl-cli world sync

# Resolve an encounter ID by fuzzy name from the free local cache
wcl-cli world search ansurek

# The classic Warcraft Logs question: this character's best parses for the current tier
wcl-cli character parses Zeepwn --server illidan --region us

# Pull-by-pull wipe progression for last night's raid report
wcl-cli report progress AbCdEf1234567890

# Check how much of the hourly points budget is left before running a big batch
wcl-cli points status

```

## Unique Features

These capabilities aren't available in any other tool for this API.

### Points-aware by design
- **`points ledger`** — See exactly which commands are eating your hourly API points budget and when you will run out.

  _Reach for this before a batch of expensive queries so an agent never blows the hourly points budget mid-task._

  ```bash
  wcl-cli points ledger --agent
  ```
- **`world search`** — Find zone, encounter, class, and spec IDs by fuzzy name from a local cache — zero API points spent (run 'world sync' once to populate it).

  _Run 'world sync' once, then use this first to resolve encounter or zone IDs before ranking and report queries, for free._

  ```bash
  wcl-cli world search ansurek --agent
  ```

### Local state that compounds
- **`character trend`** — Track how a character's parse percentiles change across weeks — history Warcraft Logs itself never stores (run 'character snapshot' after each raid night to build it).

  _Use this when the question is about improvement over time, not the current best parse._

  ```bash
  wcl-cli character trend Zeepwn --server illidan --region us --agent
  ```
- **`roster overlap`** — Attendance counts, newcomers, and missing players across multiple raid-night reports.

  _Use this when the question spans multiple reports, like who attended every night this week._

  ```bash
  wcl-cli roster overlap AbCdEf1234567890 GhIjKl0987654321 --agent
  ```

### Raid-night debrief
- **`report progress`** — One command turns a raid night's report into a pull-by-pull progression curve with boss HP per wipe.

  _Use this for post-raid debriefs on one encounter's progression instead of paging raw fight lists._

  ```bash
  wcl-cli report progress AbCdEf1234567890 --agent
  ```
- **`report parses`** — Every player's parse percentile per kill in one report, colored by Warcraft Logs tier.

  _Use this for whole-raid performance review of a single night, not one character's history._

  ```bash
  wcl-cli report parses AbCdEf1234567890 --json --select rankings
  ```
- **`report export-log`** — Rebuild a WoWCombatLog text file from a report, for tools that read raw combat logs.

  _Use this when you need the raw log behind a report and do not have the original file. It writes a file and costs roughly 10 to 20 points per raid pull and 35 per Mythic+ run, so pass `--fight` unless you want the whole report._

  ```bash
  wcl-cli report export-log AbCdEf1234567890 --fight 3 --output pull3.txt --agent
  ```

  The file is a close reconstruction, not the original. Warcraft Logs does not keep failed casts, the recording player's party and target flags, real creature GUIDs, the client build, or anything between fights. Do not upload the file to Warcraft Logs.

### Typed GraphQL, zero GraphQL
- **`rankings encounter`** — Top logs for any encounter filtered by class, spec, and metric — no GraphQL knowledge required.

  _Use this for global or regional top-log leaderboards when comparing specs or hunting reference logs._

  ```bash
  wcl-cli rankings encounter 3009 --class Mage --spec Frost --metric dps --agent
  ```

## Recipes

### Post-raid debrief in three commands

```bash
wcl-cli report progress AbCdEf1234567890 --agent
```

Pull-by-pull progression first, then report parses for percentiles, then roster overlap against last week's code for attendance.

### Narrow a huge rankings payload for an agent

```bash
wcl-cli rankings encounter 3009 --metric dps --agent --select rankings.name,rankings.amount,rankings.guild.name
```

Encounter leaderboards return deeply nested JSON; --select keeps only the fields the agent needs.

### Track improvement across weeks

```bash
wcl-cli character snapshot Zeepwn --server illidan --region us
```

Run after each raid night; character trend then charts parse movement per encounter from local history.

### Zero-point ID lookups

```bash
wcl-cli world search 'nerub' --agent
```

Run 'world sync' once to populate the cache; searches then resolve zone and encounter IDs locally without spending API points.

### Raw GraphQL escape hatch

```bash
wcl-cli graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }'
```

Anything the typed commands do not cover; the response and points spend are still recorded in the local ledger.

## Usage

Run `wcl-cli --help` for the full command reference and flag list.

## Paths & environment variables

This CLI separates local files into four path kinds:

| Kind | Contents |
|------|----------|
| `config` | User-editable settings such as `config.toml` and saved profiles |
| `data` | Durable local data: `credentials.toml`, `data.db`, and cached OAuth token sidecars |
| `state` | Runtime state such as persisted queries, jobs, and `teach.log` |
| `cache` | Regenerable HTTP/cache files |

Each kind resolves independently. The ladder is:

1. Per-kind env var: `WARCRAFT_LOGS_CONFIG_DIR`, `WARCRAFT_LOGS_DATA_DIR`, `WARCRAFT_LOGS_STATE_DIR`, or `WARCRAFT_LOGS_CACHE_DIR`
2. `--home <dir>` for this invocation
3. `WARCRAFT_LOGS_HOME` for a flat relocated root
4. XDG env vars: `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME`
5. Platform defaults matching existing installs

For containers and agent sandboxes, prefer a single relocated root:

```bash
export WARCRAFT_LOGS_HOME=/srv/warcraft-logs
wcl-cli doctor
```

Under `WARCRAFT_LOGS_HOME=/srv/warcraft-logs`, the four dirs resolve to `/srv/warcraft-logs/config`, `/srv/warcraft-logs/data`, `/srv/warcraft-logs/state`, and `/srv/warcraft-logs/cache`.

MCP servers do not receive CLI flags from the host. Put relocation in the host `env` block:

```json
{
  "mcpServers": {
    "warcraft-logs": {
      "command": "wcl-mcp",
      "env": {
        "WARCRAFT_LOGS_HOME": "/srv/warcraft-logs"
      }
    }
  }
}
```

Precedence matters in fleets: an ambient per-kind variable such as `WARCRAFT_LOGS_DATA_DIR` overrides an explicit `--home` for that kind. Use `WARCRAFT_LOGS_HOME` or the per-kind variables for durable fleet relocation; treat `--home` as the weaker per-invocation lever.

Relocation is one-way. Unsetting `WARCRAFT_LOGS_HOME` does not move files back to platform defaults, and `doctor` cannot find credentials left under a former root. Move the files manually before unsetting relocation variables.

Existing installs keep working because the platform-default rung matches the legacy layout. On the first auth write, stored secrets leave `config.toml` and are consolidated into `credentials.toml` under the data directory. Run `wcl-cli doctor --fail-on warn` to check path and credential-location warnings in automation.

> **Breaking change (v0.1.0 rename):** this CLI was previously shipped under a longer, press-branded name, and its default config/store/cache directories were derived from that name (`~/.config/…`). They are now derived from `wcl-cli` (`~/.config/wcl-cli/` and the equivalent data/state/cache dirs). Existing configuration and local state under the old paths is **not** migrated automatically — move it under the new paths (or re-run `wcl-cli auth login`) after upgrading.

## Commands

### graphql

Run raw GraphQL queries against the Warcraft Logs v2 client API

- **`wcl-cli graphql`** - Execute a raw GraphQL query (escape hatch for anything the typed commands don't cover)


### Self-learning loop

This CLI caches per-question discovery so repeat queries skip the walk and structurally similar queries get answered via entity substitution. The loop also self-captures: every invocation is journaled locally, and failed-flag corrections plus fresh teaches surface as candidates on the next `recall` for confirm/reject judgment. Agents call `recall` before discovery and fire `teach &` after answering. See the `## Automatic learning` section in `SKILL.md` for the full protocol.

- **`wcl-cli recall <query>`** - Look up cached resources for a query before running discovery
- **`wcl-cli teach`** - Record a query -> resource mapping (silent on success, safe to background with `&`)
- **`wcl-cli learnings list`** - Inspect taught rows
- **`wcl-cli learnings forget <query> --all`** - Undo a teach (scope with `--resource`/`--action`, or `--all`)
- **`wcl-cli learnings candidates`** - List auto-captured candidates awaiting confirm/reject
- **`wcl-cli learnings stats`** - Local loop metrics: recall hit rate, teach-to-reuse, playbook resolution, candidate counts
- **`wcl-cli teach-pattern`** - Install a query/resource template up front
- **`wcl-cli teach-lookup`** - Add an entity mapping (e.g. country code, team alias) for pattern substitution

Pass `--no-learn` or set `WARCRAFT_LOGS_NO_LEARN=true` to disable the loop for deterministic flows.

The local store's schema version stamp is one-way: once this version of `wcl-cli` opens the database, older binaries refuse it with a version error — upgrade the binary rather than downgrading.

## Output Formats

```bash
# Human-readable table (default in terminal, JSON when piped)
wcl-cli graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }'

# JSON for scripting and agents
wcl-cli graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }' --json

# Filter to specific fields
wcl-cli graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }' --json --select id,name,status

# Dry run — show the request without sending
wcl-cli graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }' --dry-run

# Agent mode — JSON + compact + no prompts in one flag
#   --agent also wraps stdout in an envelope (meta.source = live|local); --json alone stays bare
wcl-cli graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }' --agent
```

## Agent Usage

This CLI is designed for AI agent consumption:

- **Non-interactive** - never prompts, every input is a flag
- **Pipeable** - `--json` output to stdout, errors to stderr
- **Filterable** - `--select id,name` returns only fields you need
- **Previewable** - `--dry-run` shows the request without sending
- **Read-only by default** - this CLI does not create, update, delete, publish, send, or mutate remote resources
- **Offline-friendly** - sync/search commands can use the local SQLite store when available
- **Agent-safe by default** - no colors or formatting unless `--human-friendly` is set

Exit codes: `0` success, `1` runtime error, `2` usage error, `3` not found, `4` auth error, `5` API error, `7` rate limited, `10` config error.

## Health Check

```bash
wcl-cli doctor
```

Verifies configuration, credentials, and connectivity to the API.

## Configuration

Run `wcl-cli doctor` to see the resolved config, data, state, and cache directories. The platform-default config path is `~/.config/wcl-cli/config.toml`; `--home`, `WARCRAFT_LOGS_HOME`, and per-kind env vars can relocate it.

Static request headers can be configured under `headers`; per-command header overrides take precedence.

Environment variables:

| Name | Kind | Required | Description |
| --- | --- | --- | --- |
| `WARCRAFT_LOGS_CLIENT_ID` | per_call | Yes | Set to your API credential. |
| `WARCRAFT_LOGS_CLIENT_SECRET` | per_call | Yes | Set to your API credential. |

### agentcookie (optional)

If you use agentcookie to sync secrets across machines, this CLI auto-adopts agentcookie-managed credentials with no extra setup. When the daemon writes to this CLI's config, `wcl-cli doctor` reports `agentcookie: detected` and `auth-status` labels the source as `agentcookie`. Skip this section if you don't use agentcookie - the CLI works the same as any other.

## Troubleshooting
**Authentication errors (exit code 4)**
- Run `wcl-cli doctor` to check credentials
- Verify the environment variable is set: `echo $WARCRAFT_LOGS_CLIENT_ID`
**Not found errors (exit code 3)**
- Check the resource ID is correct
- Run the `list` command to see available items

### API-specific
- **invalid_client error when fetching a token** — Re-check WARCRAFT_LOGS_CLIENT_ID / WARCRAFT_LOGS_CLIENT_SECRET against https://www.warcraftlogs.com/api/clients; regenerate the secret if pasted with whitespace
- **GraphQL errors mentioning points or rate limits** — Run wcl-cli points status to see pointsResetIn, then wait or narrow the query; prefer cached commands like world search to spend zero points
- **character parses returns empty rankings** — Check the server slug (lowercase, hyphenated, e.g. area-52) and region (us/eu/kr/tw/cn); WCL only has data for logged raids
- **report commands return 'report not found'** — Report codes are the 16-character token from the report URL, e.g. warcraftlogs.com/reports/<code>; private reports are not visible to client-credentials tokens

## Sources & Inspiration

This CLI was built by studying these projects and resources:

- [**wcl-mcp-server**](https://github.com/adriannaps/wcl-mcp-server) — TypeScript
- [**wcl-mcp**](https://github.com/vinylflamingo/wcl-mcp) — Python
- [**warcraftlog-api-v2**](https://github.com/K0bus/warcraftlog-api-v2) — JavaScript
- [**warcraftlogs**](https://github.com/perdy/warcraftlogs) — Python
