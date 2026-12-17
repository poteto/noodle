---
schema_version: 1
expected_failure: false
bug: false
source_hash: 13287919486428042ecb9ffe80e1bd4bf948745a3b836c81d3bc686f314d8479
---

## Expected Events

```ndjson
{"type":"action","message":"$ npm test","timestamp":"2026-02-22T18:20:00Z"}
{"type":"error","message":"command exited with code 1","timestamp":"2026-02-22T18:20:01Z"}
{"type":"error","message":"Permission denied and could not request permission from user","timestamp":"2026-02-22T18:20:02Z"}
{"type":"action","message":"text:context compacted","timestamp":"2026-02-22T18:20:03Z"}
{"type":"error","message":"Rate limit exceeded","timestamp":"2026-02-22T18:20:04Z"}
{"type":"action","message":"text:turn aborted (user initiated)","timestamp":"2026-02-22T18:20:05Z"}
{"type":"error","message":"copilot exited with code 1","timestamp":"2026-02-22T18:20:06Z"}
```

## Expected Error

```json

```
