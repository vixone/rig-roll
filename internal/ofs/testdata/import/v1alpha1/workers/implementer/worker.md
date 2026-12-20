---
description: Implements the change.
workerRole: IMPLEMENT
runner: linux-small
harness:
  type: claude
  model: opus
  auth:
    source: managedSecret
    secretName: ANTHROPIC_API_KEY
---
You implement the change.
