# Local workflows

Open **Workflows** in Command or use `./watchtower workflows` as a station administrator. Each workflow records its UTC trigger, camera or station scope, options, fixed local destination, limits, enabled state, and latest run status. New workflows start disabled by default. Review the scope before choosing **Approve and enable workflow**.

| Workflow | Scope and output |
| --- | --- |
| Recording window | One camera in Scheduled recording mode. Retains footage during approved UTC windows. |
| Recording pause | One camera. Overrides every recording mode during the window and excludes the paused frames from pre-event promotion. Live view and observations remain available. |
| Camera diagnostics | One camera. Records availability, source, recording mode, transport-reported health, dimensions, and sequence. |
| Camera health | One camera. Records availability and health without transport and recording details. |
| Report | Camera or property. Saves the selected report with identifier redaction by default. |
| Intelligence briefing | Camera or property. Saves activity over the closed period and current scoped baseline findings. |
| Retention | Station. Applies the active quota and retention policy to at most 256 unprotected recordings per pass. |
| Storage maintenance | Station. Applies the same bounded retention pass and reports indexed bytes and queued file removals. |
| Evidence verification | Camera or property. Verifies the latest protected-first sample of up to 24 retained JPEGs. Records verified, unreadable, and changed results. |
| Notification summary | Station. Evaluates enabled local summary rules, including cooldown and mute settings. Delivers through the existing local inbox. |
| Backup | Station. Writes a digest-checked archive into the private station directory. |

A workflow never changes camera approval, microphone access, recording mode, or transport settings. When a camera has a managed recording window, it follows those windows in Scheduled mode. Disabling all managed windows then leaves that mode closed. Existing cameras without managed windows continue to use their camera-level UTC start and end hours. A window crossing midnight retains the original weekday for its trigger.

## Schedule and inspect

Use `./watchtower workflow JSON` to create a plan. Supply an explicit `camera_id`. Use `null` for the whole property or station where permitted. Creation of a whole-station workflow and any transition to enabled require `approved: true`.

```json
{
  "action": "create",
  "name": "Morning health check",
  "kind": "camera-health",
  "camera_id": "0123456789012345678901",
  "cadence": "daily",
  "hour": 7,
  "minute": 30
}
```

Use `action: "set_enabled"` with the returned `id`, `enabled: 1`, and `approved: true`. To disable, set `enabled: 0`. A weekly trigger takes `weekday` 0–6 starting on Sunday. Recording plans require `options.duration_minutes` from 1 to 1,440. Reports require `options.report_kind` and accept `options.redaction` as `identifiers` or `none`. Evidence verification takes `options.limit` from 1 to 24.

The supervised station checks schedules about every 15 seconds. It runs at most two due ordinary jobs and one backup per pass. Each workflow runs once per most recent eligible boundary. Station downtime skips older missed slots. Recording windows apply at frame receipt, independent of when maintenance records the run. A currently open window can take effect when enabled. Other jobs wait for the next configured boundary after approval. A run's status and result are held privately for 90 days. Read them in Command or with `./watchtower workflow-runs [RUN_ID]`. HTTP clients use administrator-authenticated `GET /v1/workflows`, `POST /v1/workflows`, and `GET /v1/workflow-runs?id=RUN_ID`.

## Scheduled backup

Scheduled backups contain the compact station database, administrator credential, optional gateway identity, and retained recordings. The source station stays online. The native helper verifies the bytes of each indexed recording and atomically publishes a complete archive. A retention race or unreadable recording fails the run. A failed run may be investigated without exposing private file paths in its receipt. The copy step has a 25-second deadline and a 256 MiB limit for the database and indexed recordings. The station holds up to seven archive or staging entries in its `backups` directory. Move verified archives to approved private storage to make space. A stopped station or interrupted worker may leave an unpublished staging entry. Inspect it while offline before removing it. Verify an archive with `./watchtower backup verify /absolute/archive`. For large or actively changing stations, stop the service and use the [offline backup procedure](operations.md).

On restart, the station checks the unfinished backup run. A published archive that passes verification under the scheduled backup limits is recorded as complete with a recovered receipt. A missing, invalid, or unverifiable archive leaves the run interrupted. The restart check uses the run's fixed archive path and leaves staging files in place.

## Automation receipts

`./watchtower workflow-receipt RUN_ID` returns `watchtower.workflow-receipt/v1` with IDs, job kind, timestamps, status and a stable error code. The receipt excludes camera identifiers, job names, footage, report content and credentials. It still contains operational timing. A supervised Dispatch workflow can inspect this receipt and reference its run ID. Keep station credentials out of the workflow definition and use the local launcher under the authorized station account.

For an existing agent run that used Watchtower, attach only the receipt to that local RunLedger run. From a Watchtower checkout, set `receipt="$(./watchtower workflow-receipt "$watchtower_run_id")"`. From the RunLedger checkout, use `./bin/runledger note "$agent_run_id" "$receipt" --ledger "$ledger_dir"`. Use RunLedger's correlation command for actual Dispatch run or Watchdog trace IDs when such an external run generated them. Watchtower's built-in jobs run locally with no model calls or telemetry uploads.
