---
name: wcl-warcraft-logs
description: "Every Warcraft Logs v2 query as a typed command, plus a points-budget ledger and parse history no other tool has. Trigger phrases: `check my parses`, `how did the raid go last night`, `top logs for this boss`, `who attended raid this week`, `warcraft logs report`, `use warcraft-logs`, `run warcraft-logs`."
author: "Andrew"
license: "Apache-2.0"
argument-hint: "<command> [args] | install cli|mcp"
allowed-tools: "Read Bash"
metadata:
  openclaw:
    requires:
      bins:
        - wcl-cli
    install:
      - kind: go
        bins: [wcl-cli]
        module: github.com/andngu/wcl-cli/cmd/wcl-cli
---

# Warcraft Logs — CLI

## Prerequisites: Install the CLI

This skill drives the `wcl-cli` binary. **You must verify the CLI is installed before invoking any command from this skill.** If it is missing, install it first:

1. Install the CLI from the source tree (requires Go 1.26.5 or newer):
   ```bash
   go install ./cmd/wcl-cli
   ```
2. Verify: `wcl-cli --version`
3. Ensure the reported install directory is on `$PATH` for the agent/runtime that will invoke this skill.

A direct Go install writes the binary to `$GOPATH/bin` (default `$HOME/go/bin`), so add that directory to `$PATH` if needed:

```bash
go install github.com/andngu/wcl-cli/cmd/wcl-cli@latest
```

If `--version` reports "command not found" after install, the runtime cannot see the binary directory on `$PATH`. Do not proceed with skill commands until verification succeeds.

The v2 API is powerful but GraphQL-gated and metered by hourly points. This CLI turns the core workflows — character parses, report analysis, encounter leaderboards, guild views — into one-line commands with automatic OAuth handling, and adds a local points ledger, parse-history trends, and an offline reference cache the hosted API cannot offer.

## When to Use This CLI

Use this CLI whenever an agent needs World of Warcraft raid-performance data: a character's parse percentiles, what happened in a specific raid report, top logs for an encounter, guild attendance, or WoW zone/encounter reference IDs. It is the right choice for scripted or repeated queries because it manages OAuth tokens automatically and tracks the hourly points budget locally.

## Anti-triggers

Do not use this CLI for:
- Do not use this CLI for private (unlisted) reports — the client-credentials flow only sees public data
- Do not use it to upload or modify combat logs; the v2 client API is read-only and uploads go through the Warcraft Logs desktop client
- Do not use it for live in-game data like current gear or M+ ratings; that is the Blizzard API, not Warcraft Logs
- Do not scrape warcraftlogs.com HTML pages through this CLI; the site is Cloudflare-protected and everything here uses the official API

## Unique Capabilities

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

## Command Reference

**graphql** — Run raw GraphQL queries against the Warcraft Logs v2 client API

- `wcl-cli graphql` — Execute a raw GraphQL query (escape hatch for anything the typed commands don't cover)


### Finding the right command

When you know what you want to do but not which command does it, ask the CLI directly:

```bash
wcl-cli which "<capability in your own words>"
```

`which` resolves a natural-language capability query to the best matching command from this CLI's curated feature index. In `--agent`/JSON mode the exit is always `0` and zero matches come back as an empty `matches` array — check its length; human mode exits `2` on no confident match — fall back to `--help` or use a narrower query.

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

## Auth Setup

Create a (free) API client at https://www.warcraftlogs.com/api/clients, then export WARCRAFT_LOGS_CLIENT_ID and WARCRAFT_LOGS_CLIENT_SECRET. The CLI exchanges them for a bearer token via the OAuth2 client-credentials flow automatically and caches it until expiry — you never handle tokens directly. This covers all public data (reports, characters, guilds, rankings); private-report access via the user flow is not part of this CLI.

Run `wcl-cli doctor` to verify setup.

## Agent Mode

Add `--agent` to any command. Expands to: `--json --compact --no-input --no-color --yes` and wraps stdout in the provenance envelope below. `--json` without `--agent` stays backward-compatible bare output.

- **Pipeable** — JSON on stdout, errors on stderr
- **Filterable** — `--select` keeps a subset of fields. Dotted paths descend into nested structures; arrays traverse element-wise. Leading envelope-collection heads (`results`, `data`, `items`, …) are optional — `--select results.name` and `--select name` project identically. Critical for keeping context small on verbose APIs:

  ```bash
  wcl-cli graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }' --agent --select id,name,status
  ```
- **Previewable** — `--dry-run` shows the request without sending
- **Offline-friendly** — sync/search commands can use the local SQLite store when available
- **Non-interactive** — never prompts, every input is a flag
- **Read-only** — do not use this CLI for create, update, delete, publish, comment, upvote, invite, order, send, or other mutating requests

### Response envelope

Under `--agent`, commands wrap output in a provenance envelope (pure `--json`/`--csv` runs stay bare for backward compatibility):

```json
{
  "meta": {"source": "live" | "local", "synced_at": "...", "reason": "..."},
  "results": <data>
}
```

Parse `.results` for data and `.meta.source` to know whether it's live or local. A human-readable `N results (live)` summary is printed to stderr only when stdout is a terminal AND no machine-format flag (`--json`, `--csv`, `--compact`, `--quiet`, `--plain`, `--select`) is set — piped/agent consumers and explicit-format runs get pure JSON on stdout.

## Paths and state

Agents should treat the CLI's path resolver as part of the runtime contract:

- Use `--home <dir>` for one invocation, or set `WARCRAFT_LOGS_HOME=<dir>` to relocate all four path kinds under one root.
- Use per-kind env vars only when a specific kind must diverge: `WARCRAFT_LOGS_CONFIG_DIR`, `WARCRAFT_LOGS_DATA_DIR`, `WARCRAFT_LOGS_STATE_DIR`, `WARCRAFT_LOGS_CACHE_DIR`.
- Resolution order is per-kind env var, `--home`, `WARCRAFT_LOGS_HOME`, XDG (`XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME`), then platform defaults.
- `config` contains settings like `config.toml` and profiles. `data` contains `credentials.toml`, `data.db`, and cached OAuth token sidecars. `state` contains persisted queries, jobs, and `teach.log`. `cache` contains regenerable HTTP/cache files.
- Stored secrets live in `credentials.toml` under the data dir. Existing legacy `config.toml` secrets are read for compatibility and leave `config.toml` on the first auth write.
- Run `wcl-cli doctor --fail-on warn` to surface path and credential-location warnings. `agent-context` exposes a schema v4 `paths` block for agents that need the resolved dirs — flat `*_dir` keys (`config_dir`, `data_dir`, `state_dir`, `cache_dir`), not `doctor`'s nested rung/source shape.
- For MCP, pass relocation through the MCP host config. The MCP binary does not inherit CLI flags:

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

Fleet precedence: an inherited per-kind env var overrides an explicit `--home` for that kind. Use `WARCRAFT_LOGS_HOME` or per-kind vars as durable fleet levers, and use `--home` only for a single invocation. Relocation is not reversible by unsetting env vars; move files manually before clearing `WARCRAFT_LOGS_HOME`, or `doctor` will not find credentials left under the former root.

## Automatic learning

This CLI ships a self-capturing learning loop. The CLI does its own bookkeeping: every invocation is journaled locally, a failed flag followed by a corrected retry auto-derives a `flag_alias` candidate, and a `teach` on a query family without a playbook auto-synthesizes a `playbook_candidate` from the session's journal. Your job is judgment only: `recall` first, act on surfaced candidates, `teach` the final answer, `playbook amend` when you observe a correction. You never record failures by hand.

### Step 1: `recall` before any discovery

Before list/search/drill commands on a new user question, run:

```bash
wcl-cli recall "<user's question>" --agent
```

The response envelope:

```json
{
  "query": "...",
  "normalized": "<normalized form>",
  "query_entities": ["..."],
  "found": true | false,
  "match_score": 0.0,
  "results": [
    { "resource_id": "...", "resource_type": "...", "venue": "...",
      "confidence": 2, "entity_match": "exact|partial|unknown",
      "source": "taught|preseed|pattern", "warnings": ["..."] }
  ],
  "mismatches": [ /* only when --debug-mismatches */ ],
  "warnings": [ /* top-level */ ],
  "candidates": [
    { "id": 12, "class": "flag_alias | playbook_candidate",
      "summary": "...", "sightings": 3, "last_seen": "...",
      "rationale": "...",
      "next_action": ["<trial command>", "wcl-cli learnings confirm 12"] }
  ],
  "playbook": {
    "query_family": "...",
    "playbook": {
      "steps": [ { "cmd": "<command with {slot} substitution>", "purpose": "..." } ],
      "entity_slots": ["$ENTITY"],
      "expected_tool_calls": 3
    },
    "slots_resolved": { "$ENTITY": { "token": "<live token>", "canonical": "<canonical>" } },
    "notes": "<workarounds + gotchas for this query family>"
  },
  "notes": "<duplicate surface for non-playbook callers>"
}
```

Envelope fields are `omitempty`: `playbook`, `candidates`, `notes`, and `mismatches` are absent (not `null`) when there is nothing to report, and a cold miss has `found: false` with an empty `results` array. Assert on key presence rather than null checks.

Empty-store short-circuit: if the store has no learnings, playbooks, or candidates yet (recall finds nothing and `learnings list` and `learnings candidates` are both empty), skip recall for the rest of this session instead of taxing every query; resume recall-first once something has been taught.

### Step 2: decision tree

Read `candidates`, `playbook`, `notes`, `results[0]`, and warnings in that order:

```
if Candidates present (warnings include "candidates_present"):
    -> candidates are try-then-confirm, never facts. Follow each candidate's
       two-step next_action verbatim: run the trial command first, then run
       `learnings confirm <id>` only after the trial verified the behavior.
       Reject a wrong candidate with `learnings reject <id>`.
    -> NEVER re-teach something recall surfaced as a candidate; confirm or
       reject that candidate instead of teaching a duplicate.
    -> candidates ride alongside playbooks and resource hits, not instead of
       them; continue with the branches below after acting on them.

if Playbook present:
    -> READ Playbook.notes verbatim FIRST (workarounds + gotchas the CLI surface doesn't expose)
    -> replay Playbook.steps in order, substituting Playbook.slots_resolved entries
       for the entity slot tokens. If a step's slot is unresolved, fall back to
       discovery for that step only.
    -> the Playbook's expected_tool_calls is a budget; if you find yourself running
       materially more, record the divergence via `wcl-cli playbook amend`
       at end-of-session.

elif Notes present (no Playbook):
    -> read Notes verbatim before any discovery step; they carry known gotchas
       for this query family even when no structured choreography exists yet.

elif Found AND Results[0].EntityMatch == "exact" AND Results[0].Confidence >= 2:
    -> skip discovery; fetch live data for Results[*].ResourceID in parallel

elif Found AND Results[0].EntityMatch == "partial":
    -> candidate hint, NOT a hit; read the resource title to validate before trusting

elif (any row in Mismatches[] when --debug-mismatches was passed):
    -> treat as cold start; the stored learning is for a different entity
       (different canonical resolved from query_entities)

else:  // Found == false, no playbook, no notes
    -> cold start; run discovery normally; teach the answer afterward (Step 4).
       If the family has no playbook yet, that teach auto-synthesizes a
       playbook candidate from this session's journal - you do not need to
       record one by hand.
```

Playbook and Notes are orthogonal to the per-resource path. A recall response can carry both a Playbook AND a `Results[]` hit - use both: the Playbook tells you which choreography to run; the resource hits short-circuit specific steps. Default to skipping `mismatches`; pass `--debug-mismatches` only when investigating cold-start surprises.

Candidate judgment details: `learnings confirm <id>` prints the candidate's full payload before materializing it - check that the printed payload matches the behavior you verified. `learnings reject <id>` tombstones the derivation signature so the same candidate does not resurface. The envelope carries only the few candidates worth acting on now; `wcl-cli learnings candidates` lists the full open set.

Graceful degradation: if `learnings confirm` is an unknown command, you are driving an older binary - ignore the candidates guidance and follow the rest of the protocol.

### Step 3: always read `warnings`

- `low_confidence`: row exists at `confidence<2`. Treat as a hint, not a skip-discovery hit.
- `resource_not_in_store`: the local store doesn't have the resource the learning points at. The match validator couldn't classify entities — direct-fetch and re-evaluate.
- `cross_alias_match` (per-result): the row was taught under a different alias and matched the live query's canonical via `entity_lookups` (e.g., a "USA" teach satisfying a "United States" recall). Trust the resource_id.
- `similar_shape_different_entity:<canonical>` (top-level): a structurally matching row exists but its canonical entity differs from the live query's. Treated as cold start; the warning carries the conflicting canonical as a hint, but the row is NOT promoted into Results.
- `ambiguous_alias` (top-level): a single query entity resolved to multiple canonicals (e.g., "Cards" → Arizona Cardinals + St. Louis Cardinals). Surface the ambiguity from context before committing to a resource.
- `candidates_present` (top-level): the envelope carries a `candidates` section. Handle it via the candidates branch in Step 2 before anything else.
- `lookup_refresh_available` (top-level): an entity in the query has no lookup row yet, but synced data could provide one. Run `wcl-cli world sync` to refresh entity lookups.
- Top-level `no_learnings_for_query_family`: the table had no rows above the Jaccard floor. Pure cold start.

### Step 4: `teach &` after finalizing your response - always

Teaching is unconditional. After resolving a query the store could not answer, background-teach the final resource mapping - no call-count threshold, no judging whether it was "worth" learning. The teach is the anchor of the loop: it triggers playbook synthesis for a family without a playbook, and same-referent phrasings fold into one family so near-duplicate teaches do not fragment the store. Fire it after assembling your user-facing response but BEFORE emitting it, with a shell `&` so the call returns immediately:

```bash
wcl-cli teach --query "<user's question>" --resource-type <type> --resource <id1> --resource <id2>
# (append shell `&` to background it)
```

Silent on success. Errors only land in `teach.log` under the resolved state dir. Teach the **most specific** resource - if the user asked a broad question and you walked through parent records to find the specific answer, teach the leaf id, not the parent. The CLI uses seeded `entity_lookups` for cross-alias resolution at recall time, so a teach under one alias (e.g., "Niners") satisfies future queries under another alias (e.g., "49ers", "San Francisco") automatically.

PII rule: teach the structural question with identifiers stripped - never include names, emails, phone numbers, account ids, or other personal identifiers in taught queries or notes. The CLI scans teach queries for obvious email/phone shapes and warns, but does not block; strip before teaching rather than relying on the warning.

### Step 5: playbooks - optional flags, automatic synthesis

You do not need to decide whether a session "deserves" a playbook: a teach on a family without one auto-synthesizes a `playbook_candidate` from the session's journal, and the next session judges it via confirm/reject. Attach explicit playbook flags only when you already hold choreography worth recording verbatim - workarounds the CLI didn't surface (silently-dropped flags, undocumented params, pagination tricks, payload gotchas). Prefer the **integrated one-call form** - record the resource learning and the playbook in the same `teach` invocation:

```bash
# Common case: record both the resource learning AND the playbook in one call.
wcl-cli teach \
  --query "<user's question>" \
  --resource <id> \
  --playbook-file ~/playbooks/<shape>.json \
  --playbook-notes-file ~/playbooks/<shape>-notes.md
# (append shell `&` to background it)

# Alternate: playbook-only (no resource to record alongside).
wcl-cli teach-playbook \
  --query "<user's question>" \
  --playbook-file ~/playbooks/<shape>.json \
  --notes-file ~/playbooks/<shape>-notes.md
```

Playbook files are JSON with `steps`, `entity_slots`, `expected_tool_calls`. Notes files are markdown carrying the gotchas verbatim. File-free callers (MCP-only agents) pass the same content inline: `--playbook-json` and `--playbook-notes` on the integrated `teach` form, `--playbook-json` and `--notes` on `teach-playbook`. On the integrated `teach` form, the playbook flags are optional - omit them entirely for a resource-only teach. On the standalone `teach-playbook` form, at least one of the playbook and notes flags must be set; both empty is rejected. Playbooks are keyed on the structural query family (entities stripped) so a recipe taught from one entity-shaped query applies to every other query of the same shape, with `slots_resolved` binding the live query's canonical at recall time.

When you DO find a playbook on a future recall, treat it as ground truth: replay the steps with `slots_resolved` substitutions, skip the discovery that the choreography already documents, and read `notes` before any step.

### Step 6: `playbook amend &` when your debug response identifies a correction

If your debug-protocol response identifies a concrete correction the notes or playbook should know — a workaround, an undocumented endpoint shape, a stale field name, observed schema drift, an empty-payload fallback — fire `playbook amend` BEFORE emitting your user-facing response. Same fire-and-forget posture as `teach`.

```bash
wcl-cli playbook amend \
  --query "<exact recall query string>" \
  --add-note "<your concrete correction>"
# (append shell `&` to background it)
```

What counts as worth amending: a behavior you OBSERVED this session that future-you would benefit from knowing. Examples worth amending:

- A workaround for a CLI surface that silently drops or misorders a flag.
- An undocumented endpoint shape (response wrapped in `{meta, results}`, payload nested two levels deeper than the docs claim).
- Observed schema drift (a field renamed, an index that shifted between seasons, a category label that the API now returns lower-cased).

What does NOT belong in notes:

- The year-specific or entity-specific answer to the user's question. That's the response, not a learning.
- Per-team / per-athlete / per-row data the playbook already retrieves at runtime.
- Statements that paraphrase what the existing notes already say.

The amend command appends to the family's existing notes with a timestamped marker (`[amend YYYY-MM-DDTHH:MMZ]: <text>`). Multiple amends accumulate; the audit trail is visible. If no playbook exists yet for the family, amend creates a notes-only one (so cold-start corrections still land).

#### PII discipline for amend notes

`playbook amend` notes are designed to be reusable generalized knowledge. Keep them clean of user-identifying content:

- **Do NOT embed** paths to user filesystems, personal API keys or tokens, user email addresses, user GitHub handles, or specific query histories tied to a single user.
- **Acceptable**: endpoint shapes, undocumented field names, API gotchas, observed schema drift, workarounds for CLI surfaces, generalizable pagination or retry tactics.

If a correction is only meaningful with user-specific context, it belongs in a personal note, not in the playbook amend.

### Measuring the loop

`wcl-cli learnings stats` reports recall hit rate, teach-to-reuse, playbook resolution rate, and candidate confirm/reject counts from the local `learn_events` table. Rates are null until they have a denominator; everything stays on this machine. Use it to check whether the loop is earning its keep for this CLI.

### Disabling learning

- `--no-learn` on a single command short-circuits both `recall` and the `teach` write path. Use for deterministic agent flows or tests that must not be affected by accumulated learnings.
- `WARCRAFT_LOGS_NO_LEARN=true` in the environment globally disables the pipeline.

## Agent Feedback

This is a compounding improvement loop for the CLI itself. Each entry should describe friction with the TOOL, so a filed issue makes the CLI better for every future agent. When you (or the agent) catch friction with the CLI, record it:

```
wcl-cli feedback "the --since flag is inclusive but docs say exclusive"
wcl-cli feedback --stdin < notes.txt
wcl-cli feedback list --json --limit 10
```

The scope contract is the CLI only. **File feedback about:**

- CLI bugs and silent failures
- missing or confusing flags (including a flag that silently drops or misorders input)
- misleading help or docs
- confusing or hard-to-parse output (including silent null returns)
- missing capabilities you had to work around

**Never file feedback about:**

- Warcraft Logs data or API results — those are data questions, not tool friction
- game content questions
- user-specific context or notes
- identifiers / PII — player or character names, report codes, emails, tokens (same discipline as the teach-loop PII rules above)

Entries are stored locally as `feedback.jsonl` under the resolved data dir. They are never delivered upstream unless a sink is configured AND either `--send` is passed or `WARCRAFT_LOGS_FEEDBACK_AUTO_SEND=true`. Default behavior is local-only. `--home`/path env vars relocate only the local ledger and store; the delivery env vars are process-global, so a relocated run can still auto-file upstream issues. Two sinks are supported (both fire when both are configured):

- **Webhook**: `WARCRAFT_LOGS_FEEDBACK_ENDPOINT=<url>` — the entry is POSTed as JSON.
- **GitHub issue**: `WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO=owner/repo` — the entry is filed as a GitHub issue labeled `agent-feedback` (title from the first line, body carries the full text plus cli/version/agent metadata). The token comes from `WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN`, `GITHUB_TOKEN`, or `GH_TOKEN` (first non-empty wins; it needs `issues: write` on the target repo). Pair with `WARCRAFT_LOGS_FEEDBACK_AUTO_SEND=true` to turn every agent feedback invocation into an issue automatically.

A failed upstream delivery never loses the entry: the local write happens first and the failure is a warning, not an error.

Write what *surprised* you, not a bug report. Short, specific, one line: one specific line about tool friction today saves every future agent the same stumble — that is the part that compounds.

## Output Delivery

Every command accepts `--deliver <sink>`. The output goes to the named sink in addition to (or instead of) stdout, so agents can route command results without hand-piping. Three sinks are supported:

| Sink | Effect |
|------|--------|
| `stdout` | Default; write to stdout only |
| `file:<path>` | Atomically write output to `<path>` (tmp + rename) |
| `webhook:<url>` | POST the output body to the URL (`application/json` or `application/x-ndjson` when `--compact`) |

Unknown schemes are refused with a structured error naming the supported set. Webhook failures return non-zero and log the URL + HTTP status on stderr.

## Named Profiles

A profile is a saved set of flag values, reused across invocations. Use it when a scheduled or recurring agent reuses the same saved flags while providing different input each run.

```
wcl-cli profile save briefing --json
wcl-cli --profile briefing graphql --query '{ rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn } }'
wcl-cli profile list --json
wcl-cli profile show briefing
wcl-cli profile delete briefing --yes
```

Explicit flags always win over profile values; profile values win over defaults. `agent-context` lists all available profiles under `available_profiles` so introspecting agents discover them at runtime.

## Exit Codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Runtime error (unclassified I/O or store failure) |
| 2 | Usage error (wrong arguments) |
| 3 | Resource not found |
| 4 | Authentication required |
| 5 | API error (upstream issue) |
| 7 | Rate limited (wait and retry) |
| 10 | Config error |

## Argument Parsing

Parse `$ARGUMENTS`:

1. **Empty, `help`, or `--help`** → show `wcl-cli --help` output
2. **Starts with `install`** → ends with `mcp` → MCP installation; otherwise → see Prerequisites above
3. **Anything else** → Direct Use (execute as CLI command with `--agent`)

## MCP Server Installation

1. Install the MCP server:
   ```bash
   go install github.com/andngu/wcl-cli/cmd/wcl-mcp@latest
   ```
2. Register with Claude Code:
   ```bash
   claude mcp add wcl-mcp -- wcl-mcp
   ```
3. Verify: `claude mcp list`

## Direct Use

1. Check if installed: `which wcl-cli`
   If not found, offer to install (see Prerequisites at the top of this skill).
2. Match the user query to the best command from the Unique Capabilities and Command Reference above.
3. Execute with the `--agent` flag:
   ```bash
   wcl-cli <command> [subcommand] [args] --agent
   ```
4. If ambiguous, drill into subcommand help: `wcl-cli <command> --help`.
