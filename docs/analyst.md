# Analyst

Open **Analyst** in Command to ask about stored activity, motion, package or animal detections, camera outages, and recording write interruptions. An administrator or a viewer with recording access can query the cameras in their current scope. Use the camera selector to constrain the question or use a registered name in the question.

- Was a package delivered today?
- What activity occurred in the driveway this morning?
- Which cameras experienced recording interruptions?
- Show camera outages last 24 hours.
- How many animal detections occurred in the backyard this week?
- When was movement detected in the garage?
- Summarize activity across my registered cameras today.

Use **What about yesterday?** to keep the last query's camera and subject, or **And in the garage?** to change the named camera with the same subject and period. Periods use UTC. The station interprets “today” from midnight, “this morning” from midnight to noon, and weeks from Monday. It also supports yesterday, yesterday morning, last week, and the last 24 hours. A named camera must resolve within the requester's scope. Select a camera when multiple registered cameras have the same name.

Analyst uses a bounded query grammar and the station's event, alert, and recording indexes. It returns camera names, timestamps, linked event or alert identifiers, and detector class and model when present. Use **View cited frame** to open a linked retained recording through the existing recording authorization. The answer shows up to 50 recent citations and the number of matching stored observations across the period. Conversation history stays in the current browser view.

Package detections count observed packages or parcels and do not confirm a delivery. Animal counts cover the station's animal and recognized animal-class labels and may include repeated sightings. Recording interruption counts use the first observed failed write for frames the station intended to retain. Older standalone recording alerts count from when the alert opened. Use the camera outage question for missing accepted input and recovery events. Coverage depends on camera availability, configured detection and retention. No recorded observations can also mean the camera or detector was unavailable.

The station processes questions locally from structured records. Analyst does not send requests to a model, accept identity searches, or fetch video for a question automatically.

## Local API and CLI

`POST /v1/analyst` takes a JSON object with a `question` of up to 250 characters and optional `camera_id`. Send the previous response's `context` with a follow-up. The response uses `watchtower.analyst/v1` and includes UTC epoch-millisecond bounds, observation totals, references, and limitations. Unknown and unauthorized camera references both return 404. The LAN device gateway does not expose this endpoint.

```sh
./watchtower analyst '{"question":"Summarize activity across my registered cameras today."}'
```
