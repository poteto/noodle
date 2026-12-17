---
schema_version: 1
expected_failure: false
bug: false
source_hash: 34b5b076981881dafa483ddbb01c2dc0d92b5effc3e56f33320993b58a8106d8
---

## Expected Events

```ndjson
{"type":"init","message":"copilot session started","timestamp":"2026-02-22T18:10:00Z"}
{"type":"action","message":"$ cat a.txt","timestamp":"2026-02-22T18:10:02Z"}
{"type":"action","message":"view /tmp/cpjson/a.txt","timestamp":"2026-02-22T18:10:03Z"}
{"type":"delta","message":"DONE","timestamp":"2026-02-22T18:10:05Z"}
{"type":"action","message":"text:DONE","timestamp":"2026-02-22T18:10:05Z"}
{"type":"result","message":"turn complete","timestamp":"2026-02-22T18:10:06Z"}
```

## Expected Error

```json

```
