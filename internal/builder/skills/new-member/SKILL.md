---
name: new-member
description: Propose one new member for an existing rig-roll factory in the Add member dialog.
---

# New member

1. Read what the owner wants the member to do. The dialog's first message
   lists the factory's members and blueprint; do not propose someone whose
   job another member already has.
2. Call `propose_member` with:
   - `name`: short and lower-case, not used by another member;
   - `role`: `spec`, `implement`, `review`, `verify`, `triage` or `custom`
     (never `foreman`: the factory has its Lead);
   - `job`: one line for the card;
   - `does`, `never`, `report`, `done`: its standing instructions, in plain
     sentences or short bullet lines.
3. Tell the owner, in one sentence, that the new member can be messaged at
   once, and that putting it on a stage of the blueprint is an edit in
   Factory config.
