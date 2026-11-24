# Error strings the server sends (wording audit)

Part of the [plan](../../plan.md) · [all docs](../../plan.md#docs-map) · [reviews](../reviews.md)

Read-only audit for the W7 reply-wording work ([code review](../reviews/code-review-2026-11-15.md)). Every `writeError(` call in `cmd/openmanage/*.go` (not tests) is listed once, with its message, who it is for, the jargon it carries and whether [plainError.ts](../../web/src/plainError.ts) already rewrites it in simple mode. Nothing was changed; this is the list the rewrite needs. It is a hand audit: no generator exists, so refreshing it means repeating the same search by hand.

How to read a row:

- **Call**: `file:line` at the branch this audit was written against.
- **Status**: the HTTP status argument (the `http.` prefix dropped).
- **Message**: the visible text; when the argument is a variable or an error value the expression is shown in backticks, since the final wording comes from elsewhere.
- **Audience**: *user can act* when the message names something the person can do (try again, check, choose, enter, wait...); *user cannot act* for internal failures, invalid requests and refusals the person cannot influence. A first-pass heuristic for the rewrite to refine.
- **Jargon**: technical words found in the visible text that a newbie would not know.
- **Covered**: `no` unless a `plainError` rule matches the text; then the rule's label.

## The calls (1610 total, 53 covered, 1557 not)

Sorted by `no` first, then by file and line.

| Call | Status | Message | Audience | Jargon | Covered |
|---|---|---|---|---|---|
| `activity.go:107` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `attention.go:109` | `StatusUnauthorized` | authentication required | user cannot act | none | no |
| `attention.go:116` | `StatusInternalServerError` | could not load dismissed items | user cannot act | none | no |
| `attention.go:121` | `StatusInternalServerError` | could not build the attention list | user cannot act | none | no |
| `attention.go:158` | `StatusBadRequest` | invalid attention item | user cannot act | none | no |
| `attention.go:165` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `attention.go:169` | `StatusBadRequest` | days must be between 1 and 30 | user cannot act | none | no |
| `attention.go:176` | `StatusInternalServerError` | could not read the attention list | user cannot act | none | no |
| `attention.go:192` | `StatusNotFound` | attention item not found | user cannot act | none | no |
| `attention.go:196` | `StatusBadRequest` | only note items can be dismissed | user cannot act | none | no |
| `attention.go:201` | `StatusInternalServerError` | could not save the dismissal | user cannot act | none | no |
| `attention.go:208` | `StatusInternalServerError` | could not save the dismissal | user cannot act | none | no |
| `attention.go:228` | `StatusInternalServerError` | could not save the dismissal | user cannot act | none | no |
| `attention.go:241` | `StatusBadRequest` | invalid attention item | user cannot act | none | no |
| `attention.go:248` | `StatusInternalServerError` | could not restore the item | user cannot act | none | no |
| `attention.go:264` | `StatusInternalServerError` | could not restore the item | user cannot act | none | no |
| `auto_channel_run.go:568` | `StatusInternalServerError` | could not load auto channel settings | user cannot act | none | no |
| `auto_channel_run.go:612` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `auto_channel_run.go:619` | `StatusInternalServerError` | could not load auto channel settings | user cannot act | none | no |
| `auto_channel_run.go:628` | `StatusInternalServerError` | could not save auto channel settings | user cannot act | none | no |
| `auto_channel_run.go:652` | `StatusInternalServerError` | could not save auto channel settings | user cannot act | none | no |
| `auto_channel_run.go:668` | `StatusInternalServerError` | could not load auto channel settings | user cannot act | none | no |
| `auto_channel_run.go:672` | `StatusConflict` | `msg` | user cannot act | none | no |
| `auto_channel_run.go:676` | `StatusConflict` | a Wi-Fi change is running; try again when it finishes | user can act | none | no |
| `auto_channel_run.go:680` | `StatusConflict` | a check is already running | user can act | none | no |
| `auto_channel_run.go:686` | `StatusBadGateway` | `err.Error()` | user cannot act | none | no |
| `auto_channel_run.go:701` | `StatusBadRequest` | invalid change id | user cannot act | none | no |
| `auto_channel_run.go:711` | `StatusNotFound` | change not found | user cannot act | none | no |
| `auto_channel_run.go:715` | `StatusInternalServerError` | could not load the change | user cannot act | none | no |
| `auto_channel_run.go:719` | `StatusConflict` | only an applied, not yet reverted automatic change can be reverted | user cannot act | none | no |
| `auto_channel_run.go:730` | `st` | `msg` | user cannot act | none | no |
| `auto_channel_run.go:734` | `StatusConflict` | the radio is now on channel %s, not %s; nothing was changed | user cannot act | none | no |
| `auto_channel_run.go:740` | `StatusBadGateway` | the revert did not finish: | user cannot act | none | no |
| `best_practice.go:238` | `status` | `msg` | user cannot act | none | no |
| `best_practice.go:244` | `StatusInternalServerError` | could not load dismissed checks | user cannot act | none | no |
| `best_practice.go:252` | `StatusInternalServerError` | could not load dismissed checks | user cannot act | none | no |
| `best_practice.go:258` | `StatusInternalServerError` | could not load dismissed checks | user cannot act | none | no |
| `best_practice.go:263` | `StatusInternalServerError` | could not load applied fixes | user cannot act | none | no |
| `best_practice.go:282` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `best_practice.go:286` | `StatusBadRequest` | invalid device or check | user can act | none | no |
| `best_practice.go:294` | `StatusInternalServerError` | could not save the change | user cannot act | none | no |
| `best_practice.go:309` | `StatusNotFound` | device not found | user cannot act | none | no |
| `best_practice.go:325` | `StatusInternalServerError` | could not save the change | user cannot act | none | no |
| `best_practice_fix.go:84` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `best_practice_fix.go:88` | `StatusBadRequest` | invalid device or check | user can act | none | no |
| `best_practice_fix.go:100` | `StatusNotFound` | device not found | user cannot act | none | no |
| `best_practice_fix.go:106` | `status` | `msg` | user cannot act | none | no |
| `best_practice_fix.go:116` | `StatusConflict` | the device no longer has this problem; run the checks again | user cannot act | none | no |
| `best_practice_fix.go:121` | `StatusConflict` | this finding has no automatic fix | user can act | none | no |
| `best_practice_fix.go:125` | `StatusBadRequest` | acknowledge that this change may make Wi-Fi clients reconnect | user can act | none | no |
| `best_practice_fix.go:132` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `best_practice_fix.go:137` | `status` | `msg` | user cannot act | none | no |
| `best_practice_fix.go:141` | `status` | `msg` | user cannot act | none | no |
| `best_practice_fix.go:147` | `StatusInternalServerError` | could not record the settings preview | user cannot act | none | no |
| `best_practice_fix.go:162` | `StatusInternalServerError` | could not record the settings preview | user cannot act | none | no |
| `best_practice_undo.go:113` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `best_practice_undo.go:120` | `StatusInternalServerError` | could not load applied fixes | user cannot act | none | no |
| `best_practice_undo.go:130` | `StatusConflict` | this fix cannot be undone (already undone, replaced by a newer fix, or too old) | user cannot act | none | no |
| `best_practice_undo.go:136` | `status` | `msg` | user cannot act | none | no |
| `chat_destinations.go:173` | `StatusInternalServerError` | could not protect the chat credentials | user cannot act | none | no |
| `chat_destinations.go:186` | `StatusInternalServerError` | could not list chat destinations | user cannot act | none | no |
| `chat_destinations.go:194` | `StatusInternalServerError` | could not list chat destinations | user cannot act | none | no |
| `chat_destinations.go:200` | `StatusInternalServerError` | could not list chat destinations | user cannot act | none | no |
| `chat_destinations.go:233` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `chat_destinations.go:237` | `StatusBadRequest` | `chatLabelRule` | user cannot act | none | no |
| `chat_destinations.go:242` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `chat_destinations.go:248` | `StatusBadRequest` | only a Telegram destination can accept commands | user cannot act | none | no |
| `chat_destinations.go:253` | `StatusInternalServerError` | could not save the chat destination | user cannot act | none | no |
| `chat_destinations.go:261` | `StatusInternalServerError` | could not save the chat destination | user cannot act | none | no |
| `chat_destinations.go:265` | `StatusInternalServerError` | could not save the chat destination | user cannot act | none | no |
| `chat_destinations.go:269` | `StatusConflict` | too many chat destinations; delete one first | user can act | none | no |
| `chat_destinations.go:275` | `StatusInternalServerError` | could not save the chat destination | user cannot act | none | no |
| `chat_destinations.go:285` | `StatusInternalServerError` | could not save the chat destination | user cannot act | none | no |
| `chat_destinations.go:289` | `StatusInternalServerError` | could not save the chat destination | user cannot act | none | no |
| `chat_destinations.go:293` | `StatusInternalServerError` | could not save the chat destination | user cannot act | none | no |
| `chat_destinations.go:310` | `StatusBadRequest` | invalid chat destination ID | user cannot act | none | no |
| `chat_destinations.go:315` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `chat_destinations.go:320` | `StatusBadRequest` | nothing to change | user cannot act | none | no |
| `chat_destinations.go:324` | `StatusBadRequest` | `chatLabelRule` | user cannot act | none | no |
| `chat_destinations.go:329` | `StatusInternalServerError` | could not update the chat destination | user cannot act | none | no |
| `chat_destinations.go:338` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `chat_destinations.go:342` | `StatusInternalServerError` | could not update the chat destination | user cannot act | none | no |
| `chat_destinations.go:346` | `StatusBadRequest` | the kind of a destination cannot change; add a new one | user cannot act | none | no |
| `chat_destinations.go:357` | `StatusBadRequest` | only a Telegram destination can accept commands | user cannot act | none | no |
| `chat_destinations.go:364` | `StatusBadRequest` | only a Telegram destination can send temporary keys as text | user cannot act | none | no |
| `chat_destinations.go:372` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `chat_destinations.go:381` | `StatusInternalServerError` | could not update the chat destination | user cannot act | none | no |
| `chat_destinations.go:385` | `StatusInternalServerError` | could not update the chat destination | user cannot act | none | no |
| `chat_destinations.go:389` | `StatusInternalServerError` | could not update the chat destination | user cannot act | none | no |
| `chat_destinations.go:393` | `StatusInternalServerError` | could not update the chat destination | user cannot act | none | no |
| `chat_destinations.go:408` | `StatusBadRequest` | invalid chat destination ID | user cannot act | none | no |
| `chat_destinations.go:413` | `StatusInternalServerError` | could not delete the chat destination | user cannot act | none | no |
| `chat_destinations.go:420` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `chat_destinations.go:424` | `StatusInternalServerError` | could not delete the chat destination | user cannot act | none | no |
| `chat_destinations.go:428` | `StatusInternalServerError` | could not delete the chat destination | user cannot act | none | no |
| `chat_destinations.go:432` | `StatusInternalServerError` | could not delete the chat destination | user cannot act | none | no |
| `chat_find.go:179` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `chat_find.go:184` | `StatusBadRequest` | send either a bot token or a destination | user cannot act | none | no |
| `chat_find.go:189` | `StatusBadRequest` | the Telegram bot token is not in the expected format | user cannot act | none | no |
| `chat_find.go:194` | `StatusBadRequest` | invalid chat destination ID | user cannot act | none | no |
| `chat_find.go:201` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `chat_find.go:205` | `StatusInternalServerError` | could not load the chat destination | user cannot act | none | no |
| `chat_find.go:209` | `StatusBadRequest` | only Telegram destinations have chats to find | user cannot act | none | no |
| `chat_find.go:222` | `StatusUnprocessableEntity` | `errChatSendInvalid.Error()` | user cannot act | none | no |
| `chat_find.go:233` | `StatusTooManyRequests` | too many chat lookups; try again later | user can act | none | no |
| `chat_find.go:247` | `StatusInternalServerError` | could not record the lookup in the audit log | user cannot act | none | no |
| `chat_find.go:253` | `fe.status` | `fe.msg` | user cannot act | none | no |
| `chat_find.go:255` | `StatusBadGateway` | `errFindChatsReach` | user cannot act | none | no |
| `claim_checks.go:240` | `StatusInternalServerError` | could not check what you told OpenManage | user cannot act | none | no |
| `claim_checks.go:265` | `StatusBadRequest` | invalid answer | user cannot act | none | no |
| `claim_checks.go:272` | `StatusInternalServerError` | could not save the answer | user cannot act | none | no |
| `claim_checks.go:278` | `StatusInternalServerError` | could not save the answer | user cannot act | none | no |
| `claim_checks.go:292` | `StatusConflict` | this question has changed; reload and look again | user can act | none | no |
| `claim_checks.go:297` | `StatusConflict` | this question has changed; reload and look again | user can act | none | no |
| `claim_checks.go:300` | `StatusInternalServerError` | could not save the answer | user cannot act | none | no |
| `claim_checks.go:304` | `StatusInternalServerError` | could not save the answer | user cannot act | none | no |
| `client_diagnosis.go:176` | `StatusBadRequest` | invalid client ID | user cannot act | none | no |
| `client_diagnosis.go:181` | `status` | `msg` | user cannot act | none | no |
| `config_change_batch.go:265` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `config_change_batch.go:273` | `StatusBadRequest` | invalid settings batch | user cannot act | none | no |
| `config_change_batch.go:278` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `config_change_batch.go:291` | `status` | `msg` | user cannot act | none | no |
| `config_change_batch.go:295` | `StatusConflict` | device settings changed since this page was loaded; refresh and review the current values | user can act | none | no |
| `config_change_batch.go:300` | `status` | `msg` | user cannot act | none | no |
| `config_change_batch.go:306` | `StatusNotFound` | device not found | user cannot act | none | no |
| `config_change_batch.go:310` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `config_change_batch.go:320` | `StatusBadRequest` | addresses can only be changed on the interface that carries the management address | user cannot act | none | no |
| `config_change_batch.go:324` | `StatusBadRequest` | the management interface is not static; make it static on the device first | user cannot act | none | no |
| `config_change_batch.go:328` | `StatusBadRequest` | the management address must be a private IPv4 address | user cannot act | none | no |
| `config_change_batch.go:355` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `config_change_batch.go:361` | `StatusBadRequest` | `routerMoveMessage` | user cannot act | none | no |
| `config_change_batch.go:365` | `StatusBadRequest` | type the device name to confirm network address changes | user can act | none | no |
| `config_change_batch.go:370` | `status` | `msg` | user cannot act | none | no |
| `config_change_batch.go:376` | `StatusInternalServerError` | could not record the settings preview | user cannot act | none | no |
| `config_change_batch.go:388` | `StatusInternalServerError` | could not record the settings preview | user cannot act | none | no |
| `config_change_batch.go:483` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `config_change_batch.go:494` | `StatusInternalServerError` | could not load settings history | user cannot act | none | no |
| `config_change_batch.go:506` | `StatusInternalServerError` | could not read settings history | user cannot act | none | no |
| `config_change_batch.go:512` | `StatusInternalServerError` | could not read settings history | user cannot act | none | no |
| `config_change_batch.go:522` | `StatusBadRequest` | invalid device or change ID | user cannot act | none | no |
| `config_change_batch.go:533` | `StatusBadRequest` | invalid confirmation | user cannot act | none | no |
| `config_change_batch.go:539` | `StatusBadRequest` | type the device name to confirm network address changes | user can act | none | no |
| `config_change_batch.go:545` | `status` | `msg` | user cannot act | none | no |
| `config_changes.go:185` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `config_changes.go:194` | `StatusInternalServerError` | could not load configuration changes | user cannot act | none | no |
| `config_changes.go:202` | `StatusInternalServerError` | could not read configuration changes | user cannot act | none | no |
| `config_changes.go:208` | `StatusInternalServerError` | could not read configuration changes | user cannot act | none | no |
| `config_changes.go:219` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `config_changes.go:230` | `StatusBadRequest` | invalid change request | user cannot act | none | no |
| `config_changes.go:235` | `StatusBadRequest` | this setting cannot be changed by OpenManage | user cannot act | none | no |
| `config_changes.go:239` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `config_changes.go:248` | `status` | `msg` | user cannot act | none | no |
| `config_changes.go:259` | `StatusBadGateway` | could not read the current value: | user cannot act | none | no |
| `config_changes.go:263` | `StatusConflict` | the device already has this value | user cannot act | none | no |
| `config_changes.go:271` | `StatusInternalServerError` | could not record the change preview | user cannot act | none | no |
| `config_changes.go:283` | `StatusBadRequest` | invalid device or change ID | user cannot act | none | no |
| `config_changes.go:294` | `status` | `msg` | user cannot act | none | no |
| `config_changes.go:319` | `StatusInternalServerError` | the change finished as but could not be recorded | user cannot act | none | no |
| `config_snapshots.go:110` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `config_snapshots.go:124` | `fail.status` | `fail.msg` | user cannot act | none | no |
| `config_snapshots.go:201` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `config_snapshots.go:210` | `StatusInternalServerError` | could not load configuration snapshots | user cannot act | none | no |
| `config_snapshots.go:218` | `StatusInternalServerError` | could not read configuration snapshots | user cannot act | none | no |
| `config_snapshots.go:224` | `StatusInternalServerError` | could not read configuration snapshots | user cannot act | none | no |
| `config_snapshots.go:236` | `StatusBadRequest` | invalid device or snapshot ID | user cannot act | snapshot | no |
| `config_snapshots.go:251` | `StatusInternalServerError` | could not load configuration snapshots | user cannot act | none | no |
| `config_snapshots.go:260` | `StatusInternalServerError` | could not read configuration snapshots | user cannot act | none | no |
| `config_snapshots.go:272` | `StatusInternalServerError` | stored snapshot could not be parsed | user cannot act | snapshot | no |
| `config_snapshots.go:279` | `StatusInternalServerError` | could not read configuration snapshots | user cannot act | none | no |
| `config_snapshots.go:284` | `StatusNotFound` | snapshot not found | user cannot act | snapshot | no |
| `config_snapshots.go:298` | `StatusBadRequest` | invalid device or snapshot ID | user cannot act | snapshot | no |
| `config_snapshots.go:307` | `StatusNotFound` | snapshot not found | user cannot act | snapshot | no |
| `config_snapshots.go:311` | `StatusInternalServerError` | could not acknowledge configuration drift | user cannot act | none | no |
| `coverage.go:178` | `StatusInternalServerError` | could not load the floor plan | user cannot act | none | no |
| `coverage.go:183` | `StatusInternalServerError` | could not load calibration samples | user cannot act | none | no |
| `coverage.go:189` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `coverage.go:196` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `coverage.go:202` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `device_backups.go:160` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_backups.go:174` | `fail.status` | `fail.msg` | user cannot act | none | no |
| `device_backups.go:296` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_backups.go:305` | `StatusInternalServerError` | could not load configuration backups | user cannot act | none | no |
| `device_backups.go:313` | `StatusInternalServerError` | could not read configuration backups | user cannot act | none | no |
| `device_backups.go:319` | `StatusInternalServerError` | could not read configuration backups | user cannot act | none | no |
| `device_backups.go:331` | `StatusBadRequest` | invalid device or backup ID | user cannot act | none | no |
| `device_backups.go:341` | `StatusBadRequest` | password is required to download a backup | user cannot act | none | no |
| `device_backups.go:360` | `StatusNotFound` | backup not found | user cannot act | none | no |
| `device_backups.go:364` | `StatusInternalServerError` | could not load the configuration backup | user cannot act | none | no |
| `device_backups.go:373` | `StatusInternalServerError` | could not record the download in the audit log | user cannot act | none | no |
| `device_backups.go:402` | `StatusBadRequest` | invalid device or backup ID | user cannot act | none | no |
| `device_backups.go:411` | `StatusInternalServerError` | could not delete the configuration backup | user cannot act | none | no |
| `device_backups.go:421` | `StatusNotFound` | backup not found | user cannot act | none | no |
| `device_backups.go:425` | `StatusConflict` | this backup is pinned for a firmware upgrade and cannot be deleted yet | user cannot act | none | no |
| `device_backups.go:438` | `StatusInternalServerError` | could not delete the configuration backup | user cannot act | none | no |
| `device_health.go:55` | `StatusNotFound` | device not found | user cannot act | none | no |
| `device_health.go:58` | `StatusUnprocessableEntity` | health checks only permit private IP addresses | user cannot act | none | no |
| `device_health.go:61` | `StatusConflict` | device must be enrolled before running a health check | user can act | none | no |
| `device_health.go:73` | `StatusInternalServerError` | could not load device | user cannot act | none | no |
| `device_health.go:128` | `StatusInternalServerError` | health check completed but its result could not be persisted | user cannot act | none | no |
| `device_health.go:150` | `StatusInternalServerError` | health check completed but its result could not be persisted | user cannot act | none | no |
| `device_restore.go:159` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_restore.go:168` | `StatusInternalServerError` | could not load restores | user cannot act | none | no |
| `device_restore.go:176` | `StatusInternalServerError` | could not read restores | user cannot act | none | no |
| `device_restore.go:182` | `StatusInternalServerError` | could not read restores | user cannot act | none | no |
| `device_restore.go:194` | `StatusBadRequest` | invalid device or backup ID | user cannot act | none | no |
| `device_restore.go:206` | `StatusBadRequest` | invalid restore request | user cannot act | none | no |
| `device_restore.go:210` | `StatusBadRequest` | password is required to restore a backup | user cannot act | none | no |
| `device_restore.go:225` | `StatusNotFound` | device not found | user cannot act | none | no |
| `device_restore.go:227` | `StatusInternalServerError` | could not load device | user cannot act | none | no |
| `device_restore.go:232` | `StatusBadRequest` | type the device name exactly to confirm the restore | user can act | none | no |
| `device_restore.go:236` | `StatusConflict` | a backup or restore is already running for this device | user cannot act | none | no |
| `device_restore.go:253` | `StatusNotFound` | backup not found | user cannot act | none | no |
| `device_restore.go:257` | `StatusInternalServerError` | could not load the configuration backup | user cannot act | none | no |
| `device_restore.go:267` | `StatusInternalServerError` | stored backup failed its integrity check | user can act | none | no |
| `device_restore.go:274` | `status` | `msg` | user cannot act | none | no |
| `device_restore.go:286` | `StatusBadGateway` | could not read the device's board before restoring | user cannot act | none | no |
| `device_restore.go:303` | `StatusInternalServerError` | could not start the restore | user cannot act | none | no |
| `device_restore.go:317` | `StatusConflict` | `busy` | user cannot act | none | no |
| `device_restore.go:326` | `StatusConflict` | a restore is already running for this device | user cannot act | none | no |
| `device_restore.go:338` | `StatusInternalServerError` | could not start the restore | user cannot act | none | no |
| `device_roles.go:19` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_roles.go:26` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `device_roles.go:33` | `StatusInternalServerError` | could not save the setting | user cannot act | none | no |
| `device_roles.go:39` | `StatusInternalServerError` | could not save the setting | user cannot act | none | no |
| `device_roles.go:43` | `StatusNotFound` | device not found | user cannot act | none | no |
| `device_roles.go:47` | `StatusInternalServerError` | could not save the setting | user cannot act | none | no |
| `device_roles.go:52` | `StatusInternalServerError` | could not save the setting | user cannot act | none | no |
| `device_roles.go:56` | `StatusInternalServerError` | could not save the setting | user cannot act | none | no |
| `device_roles.go:70` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_roles.go:78` | `StatusBadRequest` | request must set role or dhcp_host | user can act | DHCP | no |
| `device_roles.go:82` | `StatusBadRequest` | role must be access_point or router | user cannot act | none | no |
| `device_roles.go:88` | `StatusInternalServerError` | could not update device | user cannot act | none | no |
| `device_roles.go:97` | `StatusNotFound` | device not found | user cannot act | none | no |
| `device_roles.go:101` | `StatusInternalServerError` | could not update device | user cannot act | none | no |
| `device_roles.go:110` | `StatusInternalServerError` | could not update device and record audit event | user cannot act | none | no |
| `device_template.go:410` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_template.go:417` | `StatusBadRequest` | invalid template request | user cannot act | none | no |
| `device_template.go:423` | `status` | `msg` | user cannot act | none | no |
| `device_template.go:427` | `StatusConflict` | there is nothing safe to copy from this source; check the skipped items | user can act | none | no |
| `device_template.go:431` | `StatusConflict` | this setup has too many differences; copy it in smaller steps | user cannot act | none | no |
| `device_template.go:443` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_template.go:452` | `StatusBadRequest` | invalid template request | user cannot act | none | no |
| `device_template.go:456` | `StatusBadRequest` | tick the confirmation: the target's Wi-Fi restarts and its clients disconnect | user cannot act | none | no |
| `device_template.go:462` | `status` | `msg` | user cannot act | none | no |
| `device_template.go:484` | `StatusConflict` | a selected item changed after the preview; preview again | user cannot act | none | no |
| `device_template.go:488` | `StatusBadRequest` | select at least one item to copy | user can act | none | no |
| `device_template.go:493` | `StatusInternalServerError` | could not start the template run | user cannot act | none | no |
| `device_template.go:499` | `StatusInternalServerError` | could not start the template run | user cannot act | none | no |
| `device_template.go:504` | `StatusNotFound` | target device not found | user cannot act | none | no |
| `device_template.go:509` | `StatusInternalServerError` | could not start the template run | user cannot act | none | no |
| `device_template.go:514` | `StatusInternalServerError` | could not start the template run | user cannot act | none | no |
| `device_template.go:518` | `StatusConflict` | `busy` | user cannot act | none | no |
| `device_template.go:533` | `StatusInternalServerError` | could not start the template run | user cannot act | none | no |
| `device_template.go:631` | `StatusBadRequest` | invalid device or copy run | user cannot act | none | no |
| `device_template.go:637` | `StatusInternalServerError` | could not release the backup | user cannot act | none | no |
| `device_template.go:646` | `StatusConflict` | this run has no pinned backup to release, or it was already released | user cannot act | none | no |
| `device_template.go:649` | `StatusInternalServerError` | could not release the backup | user cannot act | none | no |
| `device_template.go:663` | `StatusInternalServerError` | could not release the backup | user cannot act | none | no |
| `device_template.go:900` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_template.go:906` | `StatusInternalServerError` | could not load template history | user cannot act | none | no |
| `device_template.go:915` | `StatusInternalServerError` | could not load template history | user cannot act | none | no |
| `device_wiring.go:27` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_wiring.go:38` | `StatusNotFound` | device not found | user cannot act | none | no |
| `device_wiring.go:50` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_wiring.go:55` | `StatusBadRequest` | invalid wiring | user cannot act | none | no |
| `device_wiring.go:59` | `StatusBadRequest` | the port count must be between 0 and 96 (0 means auto) | user cannot act | none | no |
| `device_wiring.go:66` | `StatusBadRequest` | the uplink must be auto, router or switch | user cannot act | none | no |
| `device_wiring.go:74` | `StatusBadRequest` | the switch name and ports must be short printable text | user can act | none | no |
| `device_wiring.go:80` | `StatusInternalServerError` | could not save the wiring | user cannot act | none | no |
| `device_wiring.go:86` | `StatusNotFound` | device not found | user cannot act | none | no |
| `device_wiring.go:90` | `StatusBadRequest` | the router is the top of the network; record its uplink port instead | user cannot act | none | no |
| `device_wiring.go:96` | `StatusInternalServerError` | could not save the wiring | user cannot act | none | no |
| `device_wiring.go:102` | `StatusInternalServerError` | could not save the wiring | user cannot act | none | no |
| `device_wiring.go:106` | `StatusInternalServerError` | could not save the wiring | user cannot act | none | no |
| `device_wiring.go:112` | `StatusInternalServerError` | could not save the wiring | user cannot act | none | no |
| `device_wiring.go:116` | `StatusInternalServerError` | could not save the wiring | user cannot act | none | no |
| `device_wiring.go:133` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `device_wiring.go:141` | `StatusBadRequest` | invalid port note | user cannot act | none | no |
| `device_wiring.go:147` | `StatusBadRequest` | invalid port name | user can act | none | no |
| `device_wiring.go:152` | `StatusBadRequest` | the note must be at most 80 printable characters | user cannot act | none | no |
| `device_wiring.go:158` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `device_wiring.go:164` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `device_wiring.go:168` | `StatusNotFound` | device not found | user cannot act | none | no |
| `device_wiring.go:184` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `device_wiring.go:188` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `device_wiring.go:197` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `device_wiring.go:202` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `devicestate_changes.go:40` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `devicestate_changes.go:47` | `StatusBadRequest` | limit must be 1 to 100 | user cannot act | none | no |
| `devicestate_changes.go:56` | `StatusInternalServerError` | could not list changes | user cannot act | none | no |
| `devicestate_changes.go:62` | `StatusInternalServerError` | could not list changes | user cannot act | none | no |
| `devicestate_changes.go:104` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `devicestate_changes.go:119` | `StatusInternalServerError` | could not keep the changes | user cannot act | none | no |
| `devicestate_changes.go:124` | `StatusInternalServerError` | could not keep the changes | user cannot act | none | no |
| `devicestate_refresh.go:134` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `devicestate_refresh.go:142` | `StatusInternalServerError` | could not read devices | user cannot act | none | no |
| `devicestate_refresh.go:149` | `StatusInternalServerError` | could not read devices | user cannot act | none | no |
| `devicestate_refresh.go:166` | `StatusNotFound` | device not found | user cannot act | none | no |
| `dhcp_check.go:374` | `StatusBadRequest` | stale_days must be 0 (off) or between and | user cannot act | none | no |
| `dhcp_check.go:382` | `status` | `msg` | user cannot act | none | no |
| `dhcp_check.go:398` | `StatusConflict` | this device is not a DHCP host with a saved snapshot yet | user cannot act | DHCP, snapshot | no |
| `dhcp_check.go:403` | `StatusInternalServerError` | could not load the address plan | user cannot act | none | no |
| `dhcp_check.go:408` | `StatusInternalServerError` | could not load the address plan | user cannot act | none | no |
| `dhcp_check.go:413` | `StatusInternalServerError` | could not load last-seen data | user cannot act | none | no |
| `dhcp_pool_suggest.go:240` | `StatusInternalServerError` | could not load address plan roles | user cannot act | none | no |
| `dhcp_reservation_changes.go:191` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `dhcp_reservation_changes.go:199` | `StatusBadRequest` | invalid reservation request | user cannot act | none | no |
| `dhcp_reservation_changes.go:204` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `dhcp_reservation_changes.go:229` | `StatusNotFound` | device not found | user cannot act | none | no |
| `dhcp_reservation_changes.go:233` | `StatusInternalServerError` | could not load device | user cannot act | none | no |
| `dhcp_reservation_changes.go:237` | `StatusUnprocessableEntity` | reservations can only be changed on the router marked as the DHCP host | user cannot act | DHCP | no |
| `dhcp_reservation_changes.go:243` | `status` | `m` | user cannot act | none | no |
| `dhcp_reservation_changes.go:269` | `StatusBadGateway` | could not read the current DHCP pool settings from the device | user cannot act | DHCP | no |
| `dhcp_reservation_changes.go:272` | `StatusBadGateway` | could not read the current reservations from the device | user cannot act | none | no |
| `dhcp_reservation_changes.go:277` | `StatusConflict` | `why` | user cannot act | none | no |
| `dhcp_reservation_changes.go:284` | `StatusInternalServerError` | could not prepare the reservation | user cannot act | none | no |
| `dhcp_reservation_changes.go:308` | `perr.Status` | `perr.Message` | user cannot act | none | no |
| `dhcp_reservation_changes.go:327` | `StatusInternalServerError` | could not record the reservation preview | user cannot act | none | no |
| `dhcp_reservation_changes.go:385` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `dhcp_reservation_changes.go:402` | `StatusInternalServerError` | could not load reservation changes | user cannot act | none | no |
| `dhcp_reservation_changes.go:415` | `StatusInternalServerError` | could not read reservation changes | user cannot act | none | no |
| `dhcp_reservation_changes.go:421` | `StatusInternalServerError` | could not read reservation changes | user cannot act | none | no |
| `dhcp_reservation_changes.go:432` | `StatusBadRequest` | invalid change ID | user cannot act | none | no |
| `dhcp_reservation_changes.go:450` | `status` | `msg` | user cannot act | none | no |
| `dhcp_reservation_changes.go:457` | `StatusInternalServerError` | the change finished as but could not be recorded | user cannot act | none | no |
| `enrollment.go:160` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `firmware_flash.go:383` | `StatusBadRequest` | invalid device or upgrade | user cannot act | none | no |
| `firmware_flash.go:391` | `StatusBadRequest` | invalid flash request | user cannot act | none | no |
| `firmware_flash.go:399` | `StatusInternalServerError` | could not inspect rollout membership | user cannot act | rollout | no |
| `firmware_flash.go:403` | `StatusForbidden` | only an administrator can flash a rollout device | user cannot act | rollout | no |
| `firmware_flash.go:409` | `StatusInternalServerError` | could not start the flash | user cannot act | none | no |
| `firmware_flash.go:419` | `StatusConflict` | rollout is no longer available for flashing | user cannot act | rollout | no |
| `firmware_flash.go:430` | `StatusNotFound` | device not found | user cannot act | none | no |
| `firmware_flash.go:434` | `StatusInternalServerError` | could not start the flash | user cannot act | none | no |
| `firmware_flash.go:438` | `StatusBadRequest` | type the device name exactly to confirm the flash | user can act | none | no |
| `firmware_flash.go:454` | `StatusNotFound` | upgrade not found | user cannot act | none | no |
| `firmware_flash.go:462` | `StatusInternalServerError` | could not start the flash | user cannot act | none | no |
| `firmware_flash.go:470` | `StatusConflict` | this upgrade is not ready, or its staged image has expired; prepare it again | user cannot act | none | no |
| `firmware_flash.go:479` | `StatusInternalServerError` | could not read the upgrade plan | user cannot act | none | no |
| `firmware_flash.go:485` | `StatusConflict` | campaign plans with warnings cannot be flashed | user cannot act | none | no |
| `firmware_flash.go:489` | `StatusBadRequest` | acknowledge every warning in the plan to flash | user cannot act | none | no |
| `firmware_flash.go:509` | `StatusConflict` | campaign device is not ready in the active batch | user cannot act | none | no |
| `firmware_flash.go:516` | `StatusConflict` | `planErr.Error()` | user cannot act | none | no |
| `firmware_flash.go:523` | `StatusConflict` | firmware job plan does not match the immutable rollout preview | user cannot act | rollout | no |
| `firmware_flash.go:530` | `StatusConflict` | device, inventory, or desired package-set revision changed before flash | user can act | inventory | no |
| `firmware_flash.go:542` | `StatusConflict` | current physical hardware qualification is required before flash | user cannot act | none | no |
| `firmware_flash.go:548` | `StatusInternalServerError` | could not check rollout flash concurrency | user cannot act | rollout | no |
| `firmware_flash.go:552` | `StatusConflict` | the rollout has reached its concurrent flash limit | user cannot act | rollout | no |
| `firmware_flash.go:558` | `StatusInternalServerError` | could not start the flash | user cannot act | none | no |
| `firmware_flash.go:562` | `StatusConflict` | `busy` | user cannot act | none | no |
| `firmware_flash.go:599` | `StatusInternalServerError` | could not start the flash | user cannot act | none | no |
| `firmware_flash.go:932` | `StatusBadRequest` | invalid device or upgrade | user cannot act | none | no |
| `firmware_flash.go:943` | `StatusInternalServerError` | could not inspect rollout membership | user cannot act | rollout | no |
| `firmware_flash.go:947` | `StatusForbidden` | only an administrator can acknowledge a campaign result | user cannot act | none | no |
| `firmware_flash.go:952` | `StatusInternalServerError` | could not acknowledge the upgrade | user cannot act | none | no |
| `firmware_flash.go:958` | `StatusNotFound` | device not found | user cannot act | none | no |
| `firmware_flash.go:961` | `StatusInternalServerError` | could not lock the device | user cannot act | none | no |
| `firmware_flash.go:966` | `StatusNotFound` | upgrade not found | user cannot act | none | no |
| `firmware_flash.go:969` | `StatusInternalServerError` | could not lock the upgrade | user cannot act | none | no |
| `firmware_flash.go:976` | `StatusInternalServerError` | could not lock the rollout | user cannot act | rollout | no |
| `firmware_flash.go:986` | `StatusConflict` | this upgrade has no finished result to acknowledge, or it was already acknowledged | user cannot act | none | no |
| `firmware_flash.go:1017` | `StatusInternalServerError` | could not acknowledge the upgrade | user cannot act | none | no |
| `firmware_flash.go:1022` | `StatusInternalServerError` | could not load the upgrade | user cannot act | none | no |
| `firmware_inventory.go:522` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `firmware_inventory.go:536` | `fail.status` | `fail.msg` | user cannot act | none | no |
| `firmware_inventory.go:642` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `firmware_inventory.go:655` | `StatusInternalServerError` | could not load the firmware inventory | user cannot act | inventory | no |
| `firmware_plan.go:96` | `StatusInternalServerError` | could not load firmware settings | user cannot act | none | no |
| `firmware_plan.go:111` | `StatusBadRequest` | invalid firmware settings | user cannot act | none | no |
| `firmware_plan.go:119` | `StatusBadRequest` | the build server address must be an https URL, or http to a private IP address | user cannot act | HTTP, HTTPS, URL | no |
| `firmware_plan.go:143` | `StatusInternalServerError` | could not save firmware settings | user cannot act | none | no |
| `firmware_plan.go:390` | `StatusConflict` | the firmware build server is turned off; an administrator can turn it on in the firmware settings | user cannot act | none | no |
| `firmware_plan.go:392` | `StatusNotFound` | the build server has no such release, target or device profile | user cannot act | none | no |
| `firmware_plan.go:394` | `StatusBadGateway` | `err.Error()` | user cannot act | none | no |
| `firmware_plan.go:829` | `StatusBadRequest` | invalid device ID or release | user cannot act | none | no |
| `firmware_plan.go:846` | `StatusConflict` | read the device's firmware inventory first | user cannot act | inventory | no |
| `firmware_plan.go:850` | `StatusInternalServerError` | could not load the firmware inventory | user cannot act | inventory | no |
| `firmware_qualification.go:228` | `StatusBadRequest` | invalid hardware qualification record | user cannot act | none | no |
| `firmware_qualification.go:233` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `firmware_qualification.go:240` | `StatusInternalServerError` | could not record hardware qualification | user cannot act | none | no |
| `firmware_qualification.go:255` | `StatusInternalServerError` | could not record hardware qualification | user cannot act | none | no |
| `firmware_qualification.go:266` | `StatusInternalServerError` | could not audit hardware qualification | user cannot act | none | no |
| `firmware_qualification.go:270` | `StatusInternalServerError` | could not record hardware qualification | user cannot act | none | no |
| `firmware_qualification.go:290` | `StatusInternalServerError` | could not list hardware qualifications | user cannot act | none | no |
| `firmware_qualification.go:298` | `StatusInternalServerError` | could not list hardware qualifications | user cannot act | none | no |
| `firmware_qualification.go:304` | `StatusInternalServerError` | could not list hardware qualifications | user cannot act | none | no |
| `firmware_qualification.go:382` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_qualification.go:387` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_qualification.go:391` | `StatusInternalServerError` | could not load the rollout | user cannot act | rollout | no |
| `firmware_qualification.go:396` | `StatusInternalServerError` | could not check hardware qualifications | user cannot act | none | no |
| `firmware_rollout.go:122` | `StatusBadRequest` | invalid firmware rollout draft | user cannot act | rollout | no |
| `firmware_rollout.go:127` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `firmware_rollout.go:140` | `StatusInternalServerError` | could not create the rollout draft | user cannot act | rollout | no |
| `firmware_rollout.go:146` | `StatusInternalServerError` | could not validate rollout devices | user cannot act | rollout | no |
| `firmware_rollout.go:162` | `StatusInternalServerError` | could not validate rollout devices | user cannot act | rollout | no |
| `firmware_rollout.go:166` | `StatusNotFound` | one or more selected devices no longer exist | user cannot act | none | no |
| `firmware_rollout.go:176` | `StatusInternalServerError` | could not create the rollout draft | user cannot act | rollout | no |
| `firmware_rollout.go:207` | `StatusInternalServerError` | could not snapshot a rollout device | user cannot act | rollout, snapshot | no |
| `firmware_rollout.go:211` | `StatusConflict` | capture a firmware inventory for every selected device before creating a rollout draft | user cannot act | inventory, rollout | no |
| `firmware_rollout.go:216` | `StatusInternalServerError` | could not read a stored firmware inventory | user cannot act | inventory | no |
| `firmware_rollout.go:231` | `StatusInternalServerError` | could not store the rollout device snapshot | user cannot act | rollout, snapshot | no |
| `firmware_rollout.go:244` | `StatusInternalServerError` | could not create the rollout draft | user cannot act | rollout | no |
| `firmware_rollout.go:287` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_rollout.go:292` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout.go:296` | `StatusInternalServerError` | could not load the rollout | user cannot act | rollout | no |
| `firmware_rollout.go:308` | `StatusInternalServerError` | could not list firmware rollouts | user cannot act | none | no |
| `firmware_rollout.go:316` | `StatusInternalServerError` | could not list firmware rollouts | user cannot act | none | no |
| `firmware_rollout.go:323` | `StatusInternalServerError` | could not list firmware rollouts | user cannot act | none | no |
| `firmware_rollout.go:331` | `StatusInternalServerError` | could not load firmware rollouts | user cannot act | none | no |
| `firmware_rollout_controller.go:111` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_rollout_controller.go:117` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_controller.go:121` | `StatusInternalServerError` | could not load the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:125` | `StatusConflict` | only a previewed rollout can be started | user cannot act | rollout | no |
| `firmware_rollout_controller.go:129` | `StatusConflict` | `err.Error()` | user cannot act | none | no |
| `firmware_rollout_controller.go:134` | `StatusInternalServerError` | could not validate physical hardware qualifications | user cannot act | none | no |
| `firmware_rollout_controller.go:156` | `StatusConflict` | device : | user cannot act | none | no |
| `firmware_rollout_controller.go:161` | `StatusInternalServerError` | could not validate rollout snapshots | user cannot act | rollout | no |
| `firmware_rollout_controller.go:165` | `StatusConflict` | a selected device, inventory, or desired package-set revision changed; create a new rollout draft | user can act | inventory, rollout | no |
| `firmware_rollout_controller.go:173` | `StatusInternalServerError` | could not start the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:178` | `StatusConflict` | a selected device was removed; create a new rollout draft | user cannot act | rollout | no |
| `firmware_rollout_controller.go:183` | `StatusInternalServerError` | could not lock the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:187` | `StatusConflict` | the rollout is no longer in previewed state | user cannot act | rollout | no |
| `firmware_rollout_controller.go:193` | `StatusInternalServerError` | could not revalidate rollout snapshots | user cannot act | rollout | no |
| `firmware_rollout_controller.go:197` | `StatusConflict` | a selected device, inventory, or desired package-set revision changed during start; create a new rollout draft | user can act | inventory, rollout | no |
| `firmware_rollout_controller.go:208` | `StatusInternalServerError` | could not check existing device upgrade reservations | user cannot act | none | no |
| `firmware_rollout_controller.go:212` | `StatusConflict` | has an open upgrade or is reserved by another active rollout | user can act | rollout | no |
| `firmware_rollout_controller.go:217` | `StatusConflict` | physical hardware qualification changed or expired; refresh qualification evidence | user can act | none | no |
| `firmware_rollout_controller.go:222` | `StatusInternalServerError` | could not link hardware qualification evidence | user cannot act | none | no |
| `firmware_rollout_controller.go:228` | `StatusInternalServerError` | could not start the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:235` | `StatusInternalServerError` | could not audit rollout start | user cannot act | rollout | no |
| `firmware_rollout_controller.go:239` | `StatusInternalServerError` | could not start the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:244` | `StatusInternalServerError` | rollout started but could not be reloaded | user cannot act | rollout | no |
| `firmware_rollout_controller.go:266` | `StatusBadRequest` | invalid rollout or device ID | user cannot act | rollout | no |
| `firmware_rollout_controller.go:272` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_controller.go:276` | `StatusInternalServerError` | could not load the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:281` | `StatusNotFound` | device is not part of this rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:285` | `StatusConflict` | the device is not queued in the currently released batch | user cannot act | none | no |
| `firmware_rollout_controller.go:289` | `StatusConflict` | only the canary can be prepared first | user cannot act | canary | no |
| `firmware_rollout_controller.go:293` | `StatusConflict` | the next batch has not been released | user cannot act | none | no |
| `firmware_rollout_controller.go:299` | `StatusConflict` | `err.Error()` | user cannot act | none | no |
| `firmware_rollout_controller.go:304` | `StatusInternalServerError` | could not validate the device snapshot | user cannot act | snapshot | no |
| `firmware_rollout_controller.go:309` | `StatusConflict` | device, inventory, or desired package-set revision changed; create a new rollout draft | user can act | inventory, rollout | no |
| `firmware_rollout_controller.go:314` | `StatusConflict` | current physical hardware qualification is required before preparing this device | user cannot act | none | no |
| `firmware_rollout_controller.go:329` | `StatusConflict` | `problem` | user cannot act | none | no |
| `firmware_rollout_controller.go:340` | `StatusInternalServerError` | could not start device preparation | user cannot act | none | no |
| `firmware_rollout_controller.go:348` | `StatusConflict` | device no longer exists | user cannot act | none | no |
| `firmware_rollout_controller.go:355` | `StatusConflict` | rollout state changed; reload before preparing a device | user can act | rollout | no |
| `firmware_rollout_controller.go:362` | `StatusConflict` | device, inventory, or desired package-set revision changed; create a new rollout draft | user can act | inventory, rollout | no |
| `firmware_rollout_controller.go:369` | `StatusConflict` | current physical hardware qualification is required | user cannot act | none | no |
| `firmware_rollout_controller.go:377` | `StatusConflict` | hardware qualification was not recorded for this campaign | user cannot act | none | no |
| `firmware_rollout_controller.go:382` | `StatusInternalServerError` | could not check device activity | user cannot act | none | no |
| `firmware_rollout_controller.go:386` | `StatusConflict` | `busy` | user cannot act | none | no |
| `firmware_rollout_controller.go:395` | `StatusConflict` | `openUpgradeMessage` | user cannot act | none | no |
| `firmware_rollout_controller.go:425` | `StatusInternalServerError` | could not start rollout device preparation | user cannot act | rollout | no |
| `firmware_rollout_controller.go:431` | `StatusInternalServerError` | could not start rollout device preparation | user cannot act | rollout | no |
| `firmware_rollout_controller.go:455` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_rollout_controller.go:461` | `StatusInternalServerError` | could not advance the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:469` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_controller.go:473` | `StatusInternalServerError` | could not load rollout state | user cannot act | rollout | no |
| `firmware_rollout_controller.go:477` | `StatusConflict` | the rollout is not waiting for a successful batch | user cannot act | rollout | no |
| `firmware_rollout_controller.go:487` | `StatusConflict` | every device in the current batch must finish all checks as done and be acknowledged before advancing | user cannot act | none | no |
| `firmware_rollout_controller.go:493` | `StatusInternalServerError` | could not inspect the next batch | user cannot act | none | no |
| `firmware_rollout_controller.go:510` | `StatusInternalServerError` | could not audit rollout advancement | user cannot act | rollout | no |
| `firmware_rollout_controller.go:516` | `StatusInternalServerError` | could not advance the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:521` | `StatusInternalServerError` | rollout advanced but could not be reloaded | user cannot act | rollout | no |
| `firmware_rollout_controller.go:537` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_rollout_controller.go:542` | `StatusBadRequest` | invalid pause request | user cannot act | none | no |
| `firmware_rollout_controller.go:550` | `StatusBadRequest` | pause reason must be 500 characters or fewer on one line | user cannot act | none | no |
| `firmware_rollout_controller.go:555` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_controller.go:557` | `StatusConflict` | could not pause the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:563` | `StatusInternalServerError` | rollout paused but could not be reloaded | user cannot act | rollout | no |
| `firmware_rollout_controller.go:575` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_rollout_controller.go:581` | `StatusInternalServerError` | could not cancel the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:587` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_controller.go:591` | `StatusInternalServerError` | could not load rollout state | user cannot act | rollout | no |
| `firmware_rollout_controller.go:595` | `StatusConflict` | a completed or cancelled rollout cannot be cancelled again | user cannot act | rollout | no |
| `firmware_rollout_controller.go:601` | `StatusInternalServerError` | could not inspect rollout jobs | user cannot act | rollout | no |
| `firmware_rollout_controller.go:605` | `StatusConflict` | cancel is allowed only before any device job starts; pause the rollout after preparation begins | user cannot act | rollout | no |
| `firmware_rollout_controller.go:610` | `StatusInternalServerError` | could not cancel the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:614` | `StatusInternalServerError` | could not cancel queued rollout devices | user cannot act | rollout | no |
| `firmware_rollout_controller.go:618` | `StatusInternalServerError` | could not audit rollout cancellation | user cannot act | rollout | no |
| `firmware_rollout_controller.go:622` | `StatusInternalServerError` | could not cancel the rollout | user cannot act | rollout | no |
| `firmware_rollout_controller.go:627` | `StatusInternalServerError` | rollout cancelled but could not be reloaded | user cannot act | rollout | no |
| `firmware_rollout_plan.go:177` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_rollout_plan.go:185` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_plan.go:189` | `StatusInternalServerError` | could not load the rollout | user cannot act | rollout | no |
| `firmware_rollout_plan.go:193` | `StatusConflict` | only an unpreviewed draft can be previewed | user cannot act | none | no |
| `firmware_rollout_plan.go:200` | `StatusInternalServerError` | could not validate rollout snapshots | user cannot act | rollout | no |
| `firmware_rollout_plan.go:204` | `StatusConflict` | a selected device, firmware inventory, or desired package-set revision has changed; create a new rollout draft | user can act | inventory, rollout | no |
| `firmware_rollout_plan.go:261` | `StatusConflict` | `pathErr.Error()` | user cannot act | none | no |
| `firmware_rollout_plan.go:263` | `StatusGatewayTimeout` | rollout preview exceeded the request time limit; no plans were saved | user cannot act | rollout | no |
| `firmware_rollout_plan.go:286` | `StatusInternalServerError` | could not save the rollout preview | user cannot act | rollout | no |
| `firmware_rollout_plan.go:294` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_plan.go:296` | `StatusInternalServerError` | could not lock the rollout | user cannot act | rollout | no |
| `firmware_rollout_plan.go:301` | `StatusConflict` | only an unpreviewed draft can be previewed | user cannot act | none | no |
| `firmware_rollout_plan.go:307` | `StatusInternalServerError` | could not lock rollout devices | user cannot act | rollout | no |
| `firmware_rollout_plan.go:323` | `StatusInternalServerError` | could not lock rollout devices | user cannot act | rollout | no |
| `firmware_rollout_plan.go:327` | `StatusConflict` | a selected device was removed; create a new rollout draft | user cannot act | rollout | no |
| `firmware_rollout_plan.go:333` | `StatusInternalServerError` | could not revalidate rollout snapshots | user cannot act | rollout | no |
| `firmware_rollout_plan.go:337` | `StatusConflict` | a selected device, firmware inventory, or desired package-set revision changed during preview; create a new rollout draft | user can act | inventory, rollout | no |
| `firmware_rollout_plan.go:349` | `StatusInternalServerError` | could not save a rollout device plan | user cannot act | rollout | no |
| `firmware_rollout_plan.go:353` | `StatusConflict` | a rollout plan was already saved; reload the campaign | user can act | rollout | no |
| `firmware_rollout_plan.go:359` | `StatusInternalServerError` | could not save the rollout preview | user cannot act | rollout | no |
| `firmware_rollout_plan.go:365` | `StatusInternalServerError` | could not audit the rollout preview | user cannot act | rollout | no |
| `firmware_rollout_plan.go:369` | `StatusInternalServerError` | could not save the rollout preview | user cannot act | rollout | no |
| `firmware_rollout_plan.go:374` | `StatusInternalServerError` | rollout preview was saved but could not be reloaded | user cannot act | rollout | no |
| `firmware_rollout_resume.go:73` | `StatusBadRequest` | invalid rollout ID | user cannot act | rollout | no |
| `firmware_rollout_resume.go:79` | `StatusInternalServerError` | could not resume the rollout | user cannot act | rollout | no |
| `firmware_rollout_resume.go:88` | `StatusNotFound` | rollout not found | user cannot act | rollout | no |
| `firmware_rollout_resume.go:92` | `StatusInternalServerError` | could not load rollout state | user cannot act | rollout | no |
| `firmware_rollout_resume.go:96` | `StatusConflict` | only a paused rollout can be resumed | user cannot act | rollout | no |
| `firmware_rollout_resume.go:100` | `StatusConflict` | this plan was never started; check and start it instead | user can act | none | no |
| `firmware_rollout_resume.go:110` | `StatusInternalServerError` | could not load rollout devices | user cannot act | rollout | no |
| `firmware_rollout_resume.go:121` | `StatusInternalServerError` | could not read rollout devices | user cannot act | rollout | no |
| `firmware_rollout_resume.go:129` | `StatusInternalServerError` | could not read rollout devices | user cannot act | rollout | no |
| `firmware_rollout_resume.go:134` | `StatusConflict` | cannot resume yet. | user cannot act | none | no |
| `firmware_rollout_resume.go:158` | `StatusInternalServerError` | could not requeue a stopped device | user cannot act | none | no |
| `firmware_rollout_resume.go:169` | `StatusInternalServerError` | could not audit the resume; the plan stays paused | user cannot act | none | no |
| `firmware_rollout_resume.go:173` | `StatusInternalServerError` | could not resume the rollout | user cannot act | rollout | no |
| `firmware_rollout_resume.go:178` | `StatusInternalServerError` | rollout resumed but could not be reloaded | user cannot act | rollout | no |
| `firmware_stock.go:90` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `firmware_stock.go:107` | `StatusConflict` | read the device's firmware inventory first | user cannot act | inventory | no |
| `firmware_stock.go:111` | `StatusInternalServerError` | could not load the firmware inventory | user cannot act | inventory | no |
| `firmware_upgrade.go:751` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `firmware_upgrade.go:759` | `StatusBadRequest` | choose a release to prepare | user can act | none | no |
| `firmware_upgrade.go:774` | `StatusInternalServerError` | could not start the upgrade | user cannot act | none | no |
| `firmware_upgrade.go:781` | `StatusNotFound` | device not found | user cannot act | none | no |
| `firmware_upgrade.go:785` | `StatusInternalServerError` | could not start the upgrade | user cannot act | none | no |
| `firmware_upgrade.go:790` | `StatusInternalServerError` | could not start the upgrade | user cannot act | none | no |
| `firmware_upgrade.go:794` | `StatusConflict` | `busy` | user cannot act | none | no |
| `firmware_upgrade.go:802` | `StatusConflict` | `openUpgradeMessage` | user cannot act | none | no |
| `firmware_upgrade.go:813` | `StatusInternalServerError` | could not start the upgrade | user cannot act | none | no |
| `firmware_upgrade.go:832` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `firmware_upgrade.go:841` | `StatusInternalServerError` | could not load firmware upgrades | user cannot act | none | no |
| `firmware_upgrade.go:849` | `StatusInternalServerError` | could not load firmware upgrades | user cannot act | none | no |
| `firmware_upgrade.go:855` | `StatusInternalServerError` | could not load firmware upgrades | user cannot act | none | no |
| `firmware_upgrade.go:867` | `StatusBadRequest` | invalid device or upgrade | user cannot act | none | no |
| `firmware_upgrade.go:877` | `StatusNotFound` | upgrade not found | user cannot act | none | no |
| `firmware_upgrade.go:881` | `StatusInternalServerError` | could not load the upgrade | user cannot act | none | no |
| `firmware_upgrade.go:887` | `StatusConflict` | this upgrade is not running any more; try again in a moment | user can act | none | no |
| `firmware_upgrade.go:910` | `StatusConflict` | this upgrade changed state; reload it | user can act | none | no |
| `firmware_upgrade.go:914` | `StatusConflict` | this upgrade can no longer be cancelled | user cannot act | none | no |
| `firmware_upgrade.go:919` | `StatusInternalServerError` | could not load the upgrade | user cannot act | none | no |
| `first_contact.go:160` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `first_contact.go:164` | `StatusBadRequest` | role must be ap or router | user cannot act | none | no |
| `first_contact.go:173` | `status` | `msg` | user cannot act | none | no |
| `first_contact.go:179` | `status` | `msg` | user cannot act | none | no |
| `first_contact.go:328` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `first_contact.go:333` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `first_run_setup.go:114` | `StatusInternalServerError` | could not read setup state | user cannot act | none | no |
| `first_run_setup.go:132` | `StatusBadRequest` | invalid JSON body | user cannot act | JSON | no |
| `first_run_setup.go:144` | `StatusConflict` | setup is already done | user cannot act | none | no |
| `first_run_setup.go:150` | `StatusForbidden` | that setup code is not right | user cannot act | none | no |
| `first_run_setup.go:156` | `StatusBadRequest` | choose a user name of 1 to 128 characters | user can act | none | no |
| `first_run_setup.go:159` | `StatusBadRequest` | the password needs at least 12 characters | user cannot act | none | no |
| `first_run_setup.go:162` | `StatusBadRequest` | the password can be at most 72 bytes | user cannot act | none | no |
| `first_run_setup.go:167` | `StatusInternalServerError` | could not set up the administrator | user cannot act | none | no |
| `first_run_setup.go:172` | `status` | `msg` | user cannot act | none | no |
| `floor_plan.go:114` | `StatusInternalServerError` | could not load floor plan | user cannot act | none | no |
| `floor_plan.go:118` | `StatusInternalServerError` | could not load floor plan | user cannot act | none | no |
| `floor_plan.go:123` | `StatusInternalServerError` | could not load floor plan | user cannot act | none | no |
| `floor_plan.go:135` | `StatusBadRequest` | invalid floor plan | user cannot act | none | no |
| `floor_plan.go:139` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `floor_plan.go:145` | `StatusInternalServerError` | could not save floor plan | user cannot act | none | no |
| `floor_plan.go:153` | `StatusInternalServerError` | could not save floor plan | user cannot act | none | no |
| `floor_plan.go:164` | `StatusInternalServerError` | could not save floor plan | user cannot act | none | no |
| `floor_plan.go:169` | `StatusBadRequest` | the plan image is too tall for its width | user cannot act | none | no |
| `floor_plan.go:183` | `StatusBadRequest` | placement refers to an unknown device | user cannot act | none | no |
| `floor_plan.go:204` | `StatusInternalServerError` | could not save floor plan | user cannot act | none | no |
| `floor_plan_image.go:142` | `StatusNotFound` | no plan image | user cannot act | none | no |
| `floor_plan_image.go:146` | `StatusInternalServerError` | could not load plan image | user cannot act | none | no |
| `floor_plan_image.go:169` | `StatusRequestEntityTooLarge` | the plan image is too large (at most 5 MB) | user cannot act | none | no |
| `floor_plan_image.go:174` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `floor_plan_image.go:180` | `StatusInternalServerError` | could not save plan image | user cannot act | none | no |
| `floor_plan_image.go:186` | `StatusInternalServerError` | could not save plan image | user cannot act | none | no |
| `floor_plan_image.go:217` | `StatusInternalServerError` | could not save plan image | user cannot act | none | no |
| `floor_plan_image.go:230` | `StatusInternalServerError` | could not remove plan image | user cannot act | none | no |
| `floor_plan_image.go:253` | `StatusInternalServerError` | could not remove plan image | user cannot act | none | no |
| `guest_bot.go:752` | `StatusBadRequest` | invalid chat destination ID | user cannot act | none | no |
| `guest_bot.go:758` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `guest_bot.go:762` | `StatusInternalServerError` | could not load the chat destination | user cannot act | none | no |
| `guest_bot.go:766` | `StatusBadRequest` | only a Telegram destination can accept commands | user cannot act | none | no |
| `guest_bot.go:772` | `StatusInternalServerError` | could not list the bot chats | user cannot act | none | no |
| `guest_bot.go:781` | `StatusInternalServerError` | could not read the bot chats | user cannot act | none | no |
| `guest_bot.go:793` | `StatusInternalServerError` | could not read the bot chats | user cannot act | none | no |
| `guest_bot.go:816` | `StatusBadRequest` | invalid chat destination ID | user cannot act | none | no |
| `guest_bot.go:821` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `guest_bot.go:826` | `StatusBadRequest` | the chat ID must be the numeric ID Telegram reports for a private chat or group | user cannot act | none | no |
| `guest_bot.go:830` | `StatusBadRequest` | role must be qr_only or qr_and_create | user cannot act | none | no |
| `guest_bot.go:834` | `StatusBadRequest` | `chatLabelRule` | user cannot act | none | no |
| `guest_bot.go:839` | `StatusInternalServerError` | could not save the bot chat | user cannot act | none | no |
| `guest_bot.go:844` | `StatusInternalServerError` | could not save the bot chat | user cannot act | none | no |
| `guest_bot.go:850` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `guest_bot.go:854` | `StatusInternalServerError` | could not load the chat destination | user cannot act | none | no |
| `guest_bot.go:858` | `StatusBadRequest` | only a Telegram destination can accept commands | user cannot act | none | no |
| `guest_bot.go:863` | `StatusInternalServerError` | could not read the bot chats | user cannot act | none | no |
| `guest_bot.go:872` | `StatusInternalServerError` | could not read the bot chats | user cannot act | none | no |
| `guest_bot.go:885` | `StatusInternalServerError` | could not read the bot chats | user cannot act | none | no |
| `guest_bot.go:889` | `StatusConflict` | this destination already has 20 allowed chats | user cannot act | none | no |
| `guest_bot.go:894` | `StatusConflict` | that chat is already on the allowlist | user cannot act | none | no |
| `guest_bot.go:900` | `StatusInternalServerError` | could not save the bot chat | user cannot act | none | no |
| `guest_bot.go:911` | `StatusInternalServerError` | could not save the bot chat | user cannot act | none | no |
| `guest_bot.go:916` | `StatusInternalServerError` | could not save the bot chat | user cannot act | none | no |
| `guest_bot.go:920` | `StatusInternalServerError` | could not save the bot chat | user cannot act | none | no |
| `guest_bot.go:936` | `StatusBadRequest` | invalid chat or destination ID | user cannot act | none | no |
| `guest_bot.go:941` | `StatusInternalServerError` | could not remove the bot chat | user cannot act | none | no |
| `guest_bot.go:949` | `StatusNotFound` | bot chat not found | user cannot act | none | no |
| `guest_bot.go:953` | `StatusInternalServerError` | could not remove the bot chat | user cannot act | none | no |
| `guest_bot.go:958` | `StatusInternalServerError` | could not remove the bot chat | user cannot act | none | no |
| `guest_bot.go:962` | `StatusInternalServerError` | could not remove the bot chat | user cannot act | none | no |
| `guest_bot.go:983` | `StatusInternalServerError` | could not read the bot setting | user cannot act | none | no |
| `guest_bot.go:988` | `StatusInternalServerError` | could not count the enabled destinations | user cannot act | none | no |
| `guest_bot.go:992` | `StatusInternalServerError` | could not count the allowed chats | user cannot act | none | no |
| `guest_bot.go:1013` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `guest_bot.go:1018` | `StatusInternalServerError` | could not save the bot setting | user cannot act | none | no |
| `guest_bot.go:1024` | `StatusInternalServerError` | could not save the bot setting | user cannot act | none | no |
| `guest_bot.go:1029` | `StatusInternalServerError` | could not save the bot setting | user cannot act | none | no |
| `guest_bot.go:1033` | `StatusInternalServerError` | could not save the bot setting | user cannot act | none | no |
| `guest_pass.go:105` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `guest_pass_keys.go:203` | `StatusNotFound` | not found | user cannot act | none | no |
| `guest_pass_keys.go:211` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `guest_pass_keys.go:217` | `StatusInternalServerError` | could not list guest passes | user cannot act | none | no |
| `guest_pass_keys.go:226` | `StatusInternalServerError` | could not read guest passes | user cannot act | none | no |
| `guest_pass_keys.go:233` | `StatusInternalServerError` | could not read guest passes | user cannot act | none | no |
| `guest_pass_keys.go:392` | `StatusNotFound` | not found | user cannot act | none | no |
| `guest_pass_keys.go:401` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `guest_pass_keys.go:406` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `guest_pass_keys.go:411` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `guest_pass_keys.go:416` | `status` | `msg` | user cannot act | none | no |
| `guest_pass_keys.go:429` | `StatusNotFound` | not found | user cannot act | none | no |
| `guest_pass_keys.go:437` | `StatusBadRequest` | invalid ID | user cannot act | none | no |
| `guest_pass_keys.go:447` | `StatusNotFound` | guest pass not found | user cannot act | none | no |
| `guest_pass_keys.go:451` | `StatusInternalServerError` | could not read the guest pass | user cannot act | none | no |
| `guest_pass_keys.go:455` | `StatusGone` | this guest pass is no longer active | user cannot act | none | no |
| `guest_pass_keys.go:460` | `StatusInternalServerError` | could not open the guest pass | user cannot act | none | no |
| `guest_pass_keys.go:471` | `StatusNotFound` | not found | user cannot act | none | no |
| `guest_pass_keys.go:480` | `StatusBadRequest` | invalid ID | user cannot act | none | no |
| `guest_pass_keys.go:489` | `StatusNotFound` | guest pass not found | user cannot act | none | no |
| `guest_pass_keys.go:493` | `StatusInternalServerError` | could not read the guest pass | user cannot act | none | no |
| `guest_pass_keys.go:497` | `StatusConflict` | this guest pass is already removed | user cannot act | none | no |
| `guest_pass_keys.go:502` | `StatusInternalServerError` | could not open the guest pass | user cannot act | none | no |
| `guest_pass_keys.go:509` | `StatusBadGateway` | the device did not remove the guest pass: | user can act | none | no |
| `guest_pass_share.go:69` | `StatusNotFound` | not found | user cannot act | none | no |
| `guest_pass_share.go:77` | `StatusBadRequest` | invalid ID | user cannot act | none | no |
| `guest_pass_share.go:82` | `status` | `msg` | user cannot act | none | no |
| `guest_pass_share.go:87` | `StatusUnprocessableEntity` | a QR code cannot be made for this network | user cannot act | none | no |
| `guest_pass_share.go:92` | `StatusInternalServerError` | could not generate the QR code | user cannot act | none | no |
| `guest_pass_share.go:97` | `StatusInternalServerError` | could not record the QR fetch in the audit log | user cannot act | none | no |
| `guest_pass_share.go:114` | `StatusNotFound` | not found | user cannot act | none | no |
| `guest_pass_share.go:122` | `StatusBadRequest` | invalid ID | user cannot act | none | no |
| `guest_pass_share.go:127` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `guest_pass_share.go:132` | `StatusBadRequest` | choose a chat destination | user can act | none | no |
| `guest_pass_share.go:136` | `StatusBadRequest` | confirm that the Wi-Fi password leaves your network before sending | user can act | none | no |
| `guest_pass_share.go:146` | `StatusTooManyRequests` | too many chat sends; try again later | user can act | none | no |
| `guest_pass_share.go:152` | `status` | `msg` | user cannot act | none | no |
| `guest_pass_share.go:157` | `StatusUnprocessableEntity` | a QR code cannot be made for this network | user cannot act | none | no |
| `guest_pass_share.go:162` | `StatusInternalServerError` | could not generate the QR code | user cannot act | none | no |
| `guest_pass_share.go:167` | `status` | `msg` | user cannot act | none | no |
| `guest_pass_share.go:184` | `StatusInternalServerError` | the message was sent, but it could not be recorded in the audit log | user cannot act | none | no |
| `guest_pass_share.go:192` | `StatusBadGateway` | `rej.Error()` | user cannot act | none | no |
| `guest_pass_share.go:194` | `StatusUnprocessableEntity` | `sendErr.Error()` | user cannot act | none | no |
| `guest_pass_share.go:196` | `StatusBadGateway` | `errChatUnreachable` | user cannot act | none | no |
| `guest_wifi_qr.go:303` | `status` | `message` | user cannot act | none | no |
| `guest_wifi_qr.go:313` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `guest_wifi_qr.go:343` | `StatusInternalServerError` | could not list devices | user cannot act | none | no |
| `guest_wifi_qr.go:372` | `StatusBadRequest` | invalid device or network | user cannot act | none | no |
| `guest_wifi_qr.go:388` | `StatusNotFound` | guest network not found in the latest snapshot | user cannot act | snapshot | no |
| `guest_wifi_qr.go:392` | `StatusUnprocessableEntity` | `ap.Reason` | user cannot act | none | no |
| `guest_wifi_qr.go:397` | `StatusUnprocessableEntity` | a QR code cannot be made for this network | user cannot act | none | no |
| `guest_wifi_qr.go:402` | `StatusInternalServerError` | could not generate the QR code | user cannot act | none | no |
| `guest_wifi_qr.go:406` | `StatusInternalServerError` | could not record the QR fetch in the audit log | user cannot act | none | no |
| `guest_wifi_send.go:260` | `StatusBadRequest` | invalid device or network | user cannot act | none | no |
| `guest_wifi_send.go:265` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `guest_wifi_send.go:270` | `StatusBadRequest` | choose a chat destination | user can act | none | no |
| `guest_wifi_send.go:274` | `StatusBadRequest` | confirm that the Wi-Fi password leaves your network before sending | user can act | none | no |
| `guest_wifi_send.go:284` | `StatusTooManyRequests` | too many chat sends; try again later | user can act | none | no |
| `guest_wifi_send.go:300` | `StatusNotFound` | guest network not found in the latest snapshot | user cannot act | snapshot | no |
| `guest_wifi_send.go:304` | `StatusUnprocessableEntity` | `ap.Reason` | user cannot act | none | no |
| `guest_wifi_send.go:309` | `StatusUnprocessableEntity` | a QR code cannot be made for this network | user cannot act | none | no |
| `guest_wifi_send.go:314` | `StatusInternalServerError` | could not generate the QR code | user cannot act | none | no |
| `guest_wifi_send.go:320` | `status` | `msg` | user cannot act | none | no |
| `guest_wifi_send.go:334` | `StatusInternalServerError` | the message was sent, but it could not be recorded in the audit log | user cannot act | none | no |
| `guest_wifi_send.go:342` | `StatusBadGateway` | `rej.Error()` | user cannot act | none | no |
| `guest_wifi_send.go:344` | `StatusUnprocessableEntity` | `sendErr.Error()` | user cannot act | none | no |
| `guest_wifi_send.go:346` | `StatusBadGateway` | `errChatUnreachable` | user cannot act | none | no |
| `ha_api.go:538` | `StatusInternalServerError` | could not load the Home Assistant placement settings | user cannot act | none | no |
| `ha_api.go:565` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `ha_api.go:571` | `StatusInternalServerError` | could not save the Home Assistant placement settings | user cannot act | none | no |
| `ha_api.go:578` | `StatusInternalServerError` | could not save the Home Assistant placement settings | user cannot act | none | no |
| `ha_api.go:596` | `StatusBadRequest` | the token must be plain text without spaces (2048 characters at most) | user cannot act | none | no |
| `ha_api.go:608` | `StatusBadRequest` | the address must look like http://homeassistant.local:8123 (no path or login) | user cannot act | HTTP | no |
| `ha_api.go:611` | `StatusBadRequest` | the CA certificate must be PEM text holding at least one certificate (at most 16 KB) | user cannot act | PEM | no |
| `ha_api.go:614` | `StatusBadRequest` | set the address and token before turning this on | user can act | none | no |
| `ha_api.go:619` | `StatusInternalServerError` | could not save the Home Assistant placement settings | user cannot act | none | no |
| `ha_api.go:624` | `StatusInternalServerError` | could not save the Home Assistant placement settings | user cannot act | none | no |
| `ha_api.go:630` | `StatusInternalServerError` | could not save the Home Assistant placement settings | user cannot act | none | no |
| `ha_api.go:634` | `StatusInternalServerError` | could not save the Home Assistant placement settings | user cannot act | none | no |
| `ha_api.go:686` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `ha_api.go:693` | `StatusInternalServerError` | could not save the mapping | user cannot act | none | no |
| `ha_api.go:697` | `StatusNotFound` | room not found | user cannot act | none | no |
| `ha_api.go:704` | `StatusInternalServerError` | could not save the mapping | user cannot act | none | no |
| `ha_api.go:714` | `StatusNotFound` | area not found | user cannot act | none | no |
| `ha_api.go:732` | `StatusInternalServerError` | could not save the mapping | user cannot act | none | no |
| `ha_api.go:749` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `ha_api.go:755` | `StatusInternalServerError` | could not save the change | user cannot act | none | no |
| `ha_api.go:761` | `StatusNotFound` | device not found | user cannot act | none | no |
| `ha_api.go:778` | `StatusInternalServerError` | could not save the change | user cannot act | none | no |
| `handler_helpers.go:21` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `home_assistant.go:450` | `StatusInternalServerError` | could not protect the broker credentials | user cannot act | none | no |
| `home_assistant.go:472` | `StatusInternalServerError` | could not load the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:548` | `StatusBadRequest` | invalid request body | user cannot act | none | no |
| `home_assistant.go:554` | `StatusInternalServerError` | could not save the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:560` | `StatusInternalServerError` | could not save the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:565` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `home_assistant.go:573` | `StatusConflict` | turn publishing off first and wait for the retained topics to be cleared before changing the broker, credentials or prefixes | user can act | none | no |
| `home_assistant.go:593` | `StatusBadRequest` | the username and password must be plain text (128 and 256 characters at most) | user cannot act | none | no |
| `home_assistant.go:597` | `StatusBadRequest` | a password needs a username | user cannot act | none | no |
| `home_assistant.go:618` | `StatusInternalServerError` | could not save the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:625` | `StatusInternalServerError` | could not save the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:629` | `StatusInternalServerError` | could not save the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:647` | `StatusInternalServerError` | could not load the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:664` | `StatusInternalServerError` | could not load the Home Assistant settings | user cannot act | none | no |
| `home_assistant.go:668` | `StatusBadRequest` | save the broker host first | user can act | none | no |
| `home_assistant.go:684` | `StatusInternalServerError` | could not load the Home Assistant settings | user cannot act | none | no |
| `ipam.go:683` | `status` | `msg` | user cannot act | none | no |
| `ipam_auto_api.go:66` | `StatusInternalServerError` | could not load the automatic rules | user cannot act | none | no |
| `ipam_auto_api.go:73` | `StatusInternalServerError` | could not read the automatic rules | user cannot act | none | no |
| `ipam_auto_api.go:83` | `StatusInternalServerError` | could not load the automatic changes | user cannot act | none | no |
| `ipam_auto_api.go:92` | `StatusInternalServerError` | could not read the automatic changes | user cannot act | none | no |
| `ipam_auto_api.go:118` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `ipam_auto_api.go:123` | `StatusBadRequest` | invalid rule | user cannot act | none | no |
| `ipam_auto_api.go:130` | `StatusBadRequest` | action must be reservation or pool_exclusion | user cannot act | none | no |
| `ipam_auto_api.go:137` | `StatusBadRequest` | invalid notification destination | user cannot act | none | no |
| `ipam_auto_api.go:151` | `StatusNotFound` | device not found | user cannot act | none | no |
| `ipam_auto_api.go:155` | `StatusInternalServerError` | could not load device | user cannot act | none | no |
| `ipam_auto_api.go:159` | `StatusUnprocessableEntity` | the automatic rule can only be set on the router marked as the DHCP host | user can act | DHCP | no |
| `ipam_auto_api.go:166` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `ipam_auto_api.go:170` | `StatusInternalServerError` | could not load the chat destination | user cannot act | none | no |
| `ipam_auto_api.go:174` | `StatusConflict` | this chat destination is turned off | user cannot act | none | no |
| `ipam_auto_api.go:180` | `StatusInternalServerError` | could not save the rule | user cannot act | none | no |
| `ipam_auto_api.go:205` | `StatusInternalServerError` | could not save the rule | user cannot act | none | no |
| `ipam_auto_api.go:257` | `StatusBadRequest` | invalid change ID | user cannot act | none | no |
| `ipam_auto_api.go:287` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `ipam_auto_api.go:299` | `StatusNotFound` | automatic change not found | user cannot act | none | no |
| `ipam_auto_api.go:303` | `StatusInternalServerError` | could not load the automatic change | user cannot act | none | no |
| `ipam_auto_api.go:307` | `StatusConflict` | only an applied automatic change can be undone | user cannot act | none | no |
| `ipam_auto_api.go:314` | `StatusConflict` | the original change record is no longer available, so it cannot be undone automatically | user cannot act | none | no |
| `ipam_auto_api.go:318` | `StatusInternalServerError` | could not read the original change | user cannot act | none | no |
| `ipam_auto_api.go:323` | `StatusConflict` | this change cannot be undone automatically | user cannot act | none | no |
| `ipam_auto_api.go:346` | `StatusBadGateway` | `msg` | user cannot act | none | no |
| `ipam_auto_api.go:353` | `StatusConflict` | this change is already being undone | user cannot act | none | no |
| `ipam_auto_api.go:361` | `status` | `msg` | user cannot act | none | no |
| `ipam_auto_api.go:373` | `StatusInternalServerError` | the undo finished as but could not be recorded | user cannot act | none | no |
| `ipam_auto_api.go:377` | `status` | `msg` | user cannot act | none | no |
| `ipam_auto_api.go:397` | `StatusInternalServerError` | could not re-enable the address | user cannot act | none | no |
| `ipam_auto_api.go:406` | `StatusConflict` | only an undone, failed or rolled back change can be re-enabled | user cannot act | none | no |
| `ipam_auto_api.go:417` | `StatusInternalServerError` | could not re-enable the address | user cannot act | none | no |
| `ipam_conflicts.go:316` | `StatusBadRequest` | `errMsg` | user cannot act | none | no |
| `ipam_notes.go:72` | `StatusBadRequest` | invalid IPv4 address | user cannot act | none | no |
| `ipam_notes.go:78` | `StatusBadRequest` | invalid note | user cannot act | none | no |
| `ipam_notes.go:84` | `StatusBadRequest` | label up to 60 and note up to 500 characters, no control characters | user cannot act | none | no |
| `ipam_notes.go:91` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `ipam_notes.go:115` | `StatusInternalServerError` | could not save the note | user cannot act | none | no |
| `ipam_plan_api.go:63` | `status` | `msg` | user cannot act | none | no |
| `ipam_plan_api.go:77` | `StatusInternalServerError` | could not load the address plan | user cannot act | none | no |
| `ipam_plan_api.go:82` | `StatusInternalServerError` | could not load the address plan | user cannot act | none | no |
| `ipam_plan_api.go:136` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `ipam_plan_api.go:141` | `StatusBadRequest` | invalid role | user cannot act | none | no |
| `ipam_plan_api.go:151` | `StatusNotFound` | that device is not a DHCP host | user cannot act | DHCP | no |
| `ipam_plan_api.go:156` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `ipam_plan_api.go:161` | `StatusInternalServerError` | could not save the role | user cannot act | none | no |
| `ipam_plan_api.go:167` | `StatusInternalServerError` | could not save the role | user cannot act | none | no |
| `ipam_plan_api.go:172` | `StatusInternalServerError` | could not load the address plan | user cannot act | none | no |
| `ipam_plan_api.go:176` | `StatusConflict` | the range overlaps the role | user cannot act | none | no |
| `ipam_plan_api.go:184` | `StatusConflict` | a router can have at most 12 roles | user cannot act | none | no |
| `ipam_plan_api.go:190` | `StatusInternalServerError` | could not save the role | user cannot act | none | no |
| `ipam_plan_api.go:194` | `StatusInternalServerError` | could not save the role | user cannot act | none | no |
| `ipam_plan_api.go:199` | `StatusInternalServerError` | could not save the role | user cannot act | none | no |
| `ipam_plan_api.go:203` | `StatusInternalServerError` | could not save the role | user cannot act | none | no |
| `ipam_plan_api.go:219` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `ipam_plan_api.go:225` | `StatusInternalServerError` | could not remove the role | user cannot act | none | no |
| `ipam_plan_api.go:231` | `StatusInternalServerError` | could not remove the role | user cannot act | none | no |
| `ipam_plan_api.go:235` | `StatusNotFound` | role not found | user cannot act | none | no |
| `ipam_plan_api.go:239` | `StatusInternalServerError` | could not remove the role | user cannot act | none | no |
| `ipam_plan_api.go:244` | `StatusInternalServerError` | could not remove the role | user cannot act | none | no |
| `ipam_plan_api.go:248` | `StatusInternalServerError` | could not remove the role | user cannot act | none | no |
| `ipam_plan_api.go:269` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `ipam_plan_api.go:274` | `StatusBadRequest` | invalid tag | user cannot act | none | no |
| `ipam_plan_api.go:279` | `StatusBadRequest` | ip must be an IPv4 address | user cannot act | none | no |
| `ipam_plan_api.go:291` | `StatusNotFound` | that device is not a DHCP host | user cannot act | DHCP | no |
| `ipam_plan_api.go:300` | `perr.Status` | `perr.Message` | user cannot act | none | no |
| `ipam_plan_api.go:307` | `StatusInternalServerError` | could not save the tag | user cannot act | none | no |
| `ipam_plan_api.go:318` | `StatusNotFound` | role not found | user cannot act | none | no |
| `ipam_plan_api.go:324` | `StatusConflict` | too many tagged devices on this router | user cannot act | none | no |
| `ipam_plan_api.go:345` | `StatusInternalServerError` | could not save the tag | user cannot act | none | no |
| `ipam_plan_auto_api.go:57` | `StatusInternalServerError` | could not load the automatic address plan | user cannot act | none | no |
| `ipam_plan_auto_api.go:64` | `StatusInternalServerError` | could not read the automatic address plan | user cannot act | none | no |
| `ipam_plan_auto_api.go:76` | `StatusInternalServerError` | could not load the automatic address plan changes | user cannot act | none | no |
| `ipam_plan_auto_api.go:84` | `StatusInternalServerError` | could not read the automatic address plan changes | user cannot act | none | no |
| `ipam_plan_auto_api.go:106` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `ipam_plan_auto_api.go:111` | `StatusBadRequest` | invalid setting | user cannot act | none | no |
| `ipam_plan_auto_api.go:118` | `StatusBadRequest` | invalid notification destination | user cannot act | none | no |
| `ipam_plan_auto_api.go:132` | `StatusNotFound` | device not found | user cannot act | none | no |
| `ipam_plan_auto_api.go:136` | `StatusInternalServerError` | could not load device | user cannot act | none | no |
| `ipam_plan_auto_api.go:140` | `StatusUnprocessableEntity` | automatic reservations can only be set on the router marked as the DHCP host | user can act | DHCP | no |
| `ipam_plan_auto_api.go:147` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `ipam_plan_auto_api.go:151` | `StatusInternalServerError` | could not load the chat destination | user cannot act | none | no |
| `ipam_plan_auto_api.go:155` | `StatusConflict` | this chat destination is turned off | user cannot act | none | no |
| `ipam_plan_auto_api.go:161` | `StatusInternalServerError` | could not save the setting | user cannot act | none | no |
| `ipam_plan_auto_api.go:182` | `StatusInternalServerError` | could not save the setting | user cannot act | none | no |
| `ipam_plan_auto_api.go:197` | `StatusBadRequest` | invalid change ID | user cannot act | none | no |
| `ipam_plan_auto_api.go:204` | `StatusInternalServerError` | could not forget the change | user cannot act | none | no |
| `ipam_plan_auto_api.go:212` | `StatusConflict` | this change is applied or in flight; undo or wait for it first | user can act | none | no |
| `ipam_plan_auto_api.go:223` | `StatusInternalServerError` | could not forget the change | user cannot act | none | no |
| `ipam_stale_auto.go:330` | `StatusInternalServerError` | could not load the stale-device rules | user cannot act | none | no |
| `ipam_stale_auto.go:338` | `StatusInternalServerError` | could not read the stale-device rules | user cannot act | none | no |
| `ipam_stale_auto.go:360` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `ipam_stale_auto.go:365` | `StatusBadRequest` | invalid rule | user cannot act | none | no |
| `ipam_stale_auto.go:369` | `StatusBadRequest` | days must be between and | user cannot act | none | no |
| `ipam_stale_auto.go:376` | `StatusBadRequest` | invalid notification destination | user cannot act | none | no |
| `ipam_stale_auto.go:390` | `StatusNotFound` | device not found | user cannot act | none | no |
| `ipam_stale_auto.go:394` | `StatusInternalServerError` | could not load device | user cannot act | none | no |
| `ipam_stale_auto.go:398` | `StatusUnprocessableEntity` | the automatic rule can only be set on the router marked as the DHCP host | user can act | DHCP | no |
| `ipam_stale_auto.go:405` | `StatusNotFound` | chat destination not found | user cannot act | none | no |
| `ipam_stale_auto.go:409` | `StatusInternalServerError` | could not load the chat destination | user cannot act | none | no |
| `ipam_stale_auto.go:413` | `StatusConflict` | this chat destination is turned off | user cannot act | none | no |
| `ipam_stale_auto.go:419` | `StatusInternalServerError` | could not save the rule | user cannot act | none | no |
| `ipam_stale_auto.go:444` | `StatusInternalServerError` | could not save the rule | user cannot act | none | no |
| `login_rate_limit.go:147` | `StatusTooManyRequests` | too many login attempts; try again later | user can act | none | no |
| `main.go:709` | `StatusUnauthorized` | authentication required | user cannot act | none | no |
| `main.go:720` | `StatusUnauthorized` | session expired or invalid | user cannot act | none | no |
| `main.go:729` | `StatusForbidden` | CSRF validation failed | user cannot act | CSRF | no |
| `main.go:744` | `StatusBadRequest` | invalid JSON body | user cannot act | JSON | no |
| `main.go:749` | `StatusBadRequest` | username or password is too long | user cannot act | none | no |
| `main.go:772` | `StatusUnauthorized` | invalid username or password | user cannot act | none | no |
| `main.go:780` | `StatusInternalServerError` | could not create session | user cannot act | none | no |
| `main.go:785` | `StatusInternalServerError` | could not create session | user cannot act | none | no |
| `main.go:790` | `StatusInternalServerError` | could not create session | user cannot act | none | no |
| `main.go:804` | `StatusInternalServerError` | could not create session and audit event | user cannot act | none | no |
| `main.go:819` | `StatusUnauthorized` | authentication required | user cannot act | none | no |
| `main.go:824` | `StatusUnauthorized` | session requires login | user cannot act | none | no |
| `main.go:834` | `StatusUnauthorized` | authentication required | user cannot act | none | no |
| `main.go:839` | `StatusInternalServerError` | could not end session | user cannot act | none | no |
| `main.go:845` | `StatusInternalServerError` | could not end session | user cannot act | none | no |
| `main.go:853` | `StatusInternalServerError` | could not end session and record audit event | user cannot act | none | no |
| `main.go:894` | `StatusInternalServerError` | could not read devices | user cannot act | none | no |
| `main.go:933` | `StatusBadRequest` | invalid JSON body | user cannot act | JSON | no |
| `main.go:940` | `StatusBadRequest` | role must be access_point or router | user cannot act | none | no |
| `main.go:948` | `StatusBadRequest` | name and address are required | user can act | none | no |
| `main.go:952` | `StatusBadRequest` | device fields are too long | user cannot act | none | no |
| `main.go:958` | `StatusInternalServerError` | could not create device | user cannot act | none | no |
| `main.go:963` | `StatusConflict` | a device with this address already exists | user cannot act | none | no |
| `main.go:966` | `StatusInternalServerError` | could not create device | user cannot act | none | no |
| `main.go:983` | `StatusInternalServerError` | could not create device and record audit event | user cannot act | none | no |
| `main.go:992` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `main.go:999` | `StatusNotFound` | device not found | user cannot act | none | no |
| `main.go:1019` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `main.go:1025` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `main.go:1032` | `StatusInternalServerError` | could not delete device | user cannot act | none | no |
| `main.go:1039` | `StatusNotFound` | device not found | user cannot act | none | no |
| `main.go:1043` | `StatusInternalServerError` | could not delete device | user cannot act | none | no |
| `main.go:1047` | `StatusBadRequest` | type the device name to confirm | user can act | none | no |
| `main.go:1052` | `StatusInternalServerError` | could not delete device | user cannot act | none | no |
| `main.go:1056` | `StatusConflict` | ; wait for it to finish before removing the device | user can act | none | no |
| `main.go:1061` | `StatusInternalServerError` | could not delete device | user cannot act | none | no |
| `main.go:1065` | `StatusConflict` | this device has %d backup(s), which would be deleted with it; confirm to delete them too | user can act | none | no |
| `main.go:1069` | `StatusInternalServerError` | could not delete device | user cannot act | none | no |
| `main.go:1073` | `StatusInternalServerError` | could not delete device | user cannot act | none | no |
| `main.go:1081` | `StatusInternalServerError` | could not delete device and record audit event | user cannot act | none | no |
| `main.go:1120` | `StatusBadRequest` | before must be an RFC 3339 time | user cannot act | none | no |
| `main.go:1128` | `StatusBadRequest` | invalid device filter | user cannot act | none | no |
| `main.go:1136` | `StatusBadRequest` | invalid action filter | user cannot act | none | no |
| `main.go:1149` | `StatusInternalServerError` | could not query audit events | user cannot act | none | no |
| `main.go:1157` | `StatusInternalServerError` | could not read audit events | user cannot act | none | no |
| `main.go:1163` | `StatusInternalServerError` | could not read audit events | user cannot act | none | no |
| `maintenance_ops.go:91` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `maintenance_ops.go:103` | `status` | `msg` | user cannot act | none | no |
| `maintenance_ops.go:114` | `StatusBadGateway` | could not read the device services | user cannot act | none | no |
| `maintenance_ops.go:174` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `maintenance_ops.go:182` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `maintenance_ops.go:187` | `StatusBadRequest` | unknown maintenance action | user cannot act | none | no |
| `maintenance_ops.go:196` | `status` | `msg` | user cannot act | none | no |
| `maintenance_ops.go:200` | `status` | `msg` | user cannot act | none | no |
| `maintenance_ops.go:212` | `StatusBadGateway` | `msg` | user cannot act | none | no |
| `maintenance_ops.go:219` | `StatusInternalServerError` | could not record the action in the audit log; nothing was run | user cannot act | none | no |
| `monitoring.go:87` | `StatusInternalServerError` | could not load monitoring settings | user cannot act | none | no |
| `monitoring.go:119` | `StatusBadRequest` | request must contain a single JSON object | user cannot act | JSON | no |
| `monitoring.go:121` | `StatusBadRequest` | invalid monitoring settings | user cannot act | none | no |
| `monitoring.go:126` | `StatusBadRequest` | monitoring interval must be between 60 and 3600 seconds | user cannot act | none | no |
| `monitoring.go:130` | `StatusBadRequest` | snapshot interval must be between 900 and 86400 seconds | user cannot act | snapshot | no |
| `monitoring.go:134` | `StatusBadRequest` | client poll interval must be between 60 and 600 seconds | user cannot act | none | no |
| `monitoring.go:138` | `StatusBadRequest` | backup interval must be between 1 and 30 days | user cannot act | none | no |
| `monitoring.go:142` | `StatusBadRequest` | backup retention must be between 1 and 20 | user cannot act | none | no |
| `monitoring.go:146` | `StatusBadRequest` | roam history must be kept between 1 and 365 days | user cannot act | none | no |
| `monitoring.go:150` | `StatusBadRequest` | invalid alert destination | user cannot act | none | no |
| `monitoring.go:154` | `StatusBadRequest` | digest weekday must be between 1 (Monday) and 7 (Sunday) | user cannot act | digest | no |
| `monitoring.go:158` | `StatusBadRequest` | digest hour must be between 0 and 23 | user cannot act | digest | no |
| `monitoring.go:164` | `StatusInternalServerError` | could not save monitoring settings | user cannot act | none | no |
| `monitoring.go:200` | `StatusInternalServerError` | could not save monitoring settings and audit event | user cannot act | none | no |
| `monitoring.go:212` | `StatusBadRequest` | limit must be between 1 and 100 | user cannot act | none | no |
| `monitoring.go:222` | `StatusInternalServerError` | could not load monitoring history | user cannot act | none | no |
| `monitoring.go:231` | `StatusInternalServerError` | could not read monitoring history | user cannot act | none | no |
| `monitoring.go:237` | `StatusInternalServerError` | could not read monitoring history | user cannot act | none | no |
| `network_state.go:126` | `StatusInternalServerError` | could not build the network state | user cannot act | none | no |
| `network_switches.go:96` | `StatusInternalServerError` | could not load switches | user cannot act | none | no |
| `network_switches.go:104` | `StatusInternalServerError` | could not read switches | user cannot act | none | no |
| `network_switches.go:110` | `StatusInternalServerError` | could not read switches | user cannot act | none | no |
| `network_switches.go:127` | `StatusBadRequest` | invalid switch | user cannot act | none | no |
| `network_switches.go:134` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `network_switches.go:140` | `StatusInternalServerError` | could not create the switch | user cannot act | none | no |
| `network_switches.go:159` | `StatusInternalServerError` | could not create the switch | user cannot act | none | no |
| `network_switches.go:171` | `StatusBadRequest` | invalid switch ID | user cannot act | none | no |
| `network_switches.go:181` | `StatusBadRequest` | invalid switch | user cannot act | none | no |
| `network_switches.go:185` | `StatusBadRequest` | request must change at least one field | user cannot act | none | no |
| `network_switches.go:191` | `StatusInternalServerError` | could not update the switch | user cannot act | none | no |
| `network_switches.go:198` | `StatusNotFound` | switch not found | user cannot act | none | no |
| `network_switches.go:202` | `StatusInternalServerError` | could not update the switch | user cannot act | none | no |
| `network_switches.go:219` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `network_switches.go:227` | `StatusNotFound` | switch not found | user cannot act | none | no |
| `network_switches.go:242` | `StatusInternalServerError` | could not update the switch | user cannot act | none | no |
| `network_switches.go:254` | `StatusBadRequest` | invalid switch ID | user cannot act | none | no |
| `network_switches.go:260` | `StatusInternalServerError` | could not remove the switch | user cannot act | none | no |
| `network_switches.go:267` | `StatusNotFound` | switch not found | user cannot act | none | no |
| `network_switches.go:282` | `StatusInternalServerError` | could not remove the switch | user cannot act | none | no |
| `network_users.go:37` | `StatusInternalServerError` | could not load network users | user cannot act | none | no |
| `network_users.go:45` | `StatusInternalServerError` | could not read network users | user cannot act | none | no |
| `network_users.go:51` | `StatusInternalServerError` | could not read network users | user cannot act | none | no |
| `network_users.go:66` | `StatusBadRequest` | invalid network user | user cannot act | none | no |
| `network_users.go:70` | `StatusBadRequest` | username must be 1-64 letters, digits, dots, dashes or underscores, starting with a letter or digit | user cannot act | none | no |
| `network_users.go:74` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `network_users.go:79` | `StatusInternalServerError` | could not create network user | user cannot act | none | no |
| `network_users.go:85` | `StatusInternalServerError` | could not create network user | user cannot act | none | no |
| `network_users.go:94` | `StatusConflict` | a network user with that username already exists | user cannot act | none | no |
| `network_users.go:109` | `StatusInternalServerError` | could not create network user | user cannot act | none | no |
| `network_users.go:121` | `StatusBadRequest` | invalid network user ID | user cannot act | none | no |
| `network_users.go:128` | `StatusBadRequest` | request must set disabled | user can act | none | no |
| `network_users.go:134` | `StatusInternalServerError` | could not update network user | user cannot act | none | no |
| `network_users.go:141` | `StatusNotFound` | network user not found | user cannot act | none | no |
| `network_users.go:161` | `StatusInternalServerError` | could not update network user | user cannot act | none | no |
| `network_users.go:176` | `StatusBadRequest` | invalid network user ID | user cannot act | none | no |
| `network_users.go:183` | `StatusBadRequest` | invalid password request | user cannot act | none | no |
| `network_users.go:187` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `network_users.go:192` | `StatusInternalServerError` | could not reset password | user cannot act | none | no |
| `network_users.go:198` | `StatusInternalServerError` | could not reset password | user cannot act | none | no |
| `network_users.go:206` | `StatusNotFound` | network user not found | user cannot act | none | no |
| `network_users.go:221` | `StatusInternalServerError` | could not reset password | user cannot act | none | no |
| `network_users.go:245` | `StatusInternalServerError` | could not load RADIUS clients | user cannot act | RADIUS | no |
| `network_users.go:253` | `StatusInternalServerError` | could not read RADIUS clients | user cannot act | RADIUS | no |
| `network_users.go:259` | `StatusInternalServerError` | could not read RADIUS clients | user cannot act | RADIUS | no |
| `network_users.go:264` | `StatusInternalServerError` | could not load the RADIUS certificate | user cannot act | RADIUS | no |
| `network_users.go:270` | `StatusInternalServerError` | could not load RADIUS settings | user cannot act | RADIUS | no |
| `network_users.go:292` | `StatusBadRequest` | invalid RADIUS settings | user cannot act | RADIUS | no |
| `network_users.go:297` | `StatusBadRequest` | the OpenManage address must be a private IP address, such as 192.168.1.10 | user cannot act | none | no |
| `network_users.go:303` | `StatusInternalServerError` | could not save RADIUS settings | user cannot act | RADIUS | no |
| `network_users.go:317` | `StatusInternalServerError` | could not save RADIUS settings | user cannot act | RADIUS | no |
| `network_users.go:332` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `network_users.go:337` | `StatusServiceUnavailable` | `err.Error()` | user cannot act | none | no |
| `network_users.go:343` | `StatusInternalServerError` | could not create RADIUS secret | user cannot act | RADIUS | no |
| `network_users.go:350` | `StatusNotFound` | device not found | user cannot act | none | no |
| `network_users.go:354` | `StatusInternalServerError` | could not create RADIUS secret | user cannot act | RADIUS | no |
| `network_users.go:359` | `StatusBadRequest` | device address must be a private IP address | user cannot act | none | no |
| `network_users.go:364` | `StatusInternalServerError` | could not create RADIUS secret | user cannot act | RADIUS | no |
| `network_users.go:369` | `StatusInternalServerError` | could not create RADIUS secret | user cannot act | RADIUS | no |
| `network_users.go:388` | `StatusInternalServerError` | could not create RADIUS secret | user cannot act | RADIUS | no |
| `network_users.go:402` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `network_users.go:408` | `StatusInternalServerError` | could not remove RADIUS secret | user cannot act | RADIUS | no |
| `network_users.go:414` | `StatusNotFound` | device has no RADIUS secret | user cannot act | RADIUS | no |
| `network_users.go:424` | `StatusInternalServerError` | could not remove RADIUS secret | user cannot act | RADIUS | no |
| `nrsyncd_status.go:34` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `nrsyncd_status.go:41` | `status` | `msg` | user cannot act | none | no |
| `operations.go:92` | `StatusUnauthorized` | authentication required | user cannot act | none | no |
| `operations.go:97` | `StatusForbidden` | insufficient role for this action | user cannot act | none | no |
| `package_install.go:130` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_install.go:138` | `StatusBadRequest` | invalid install request | user can act | none | no |
| `package_install.go:145` | `StatusInternalServerError` | could not start the install | user cannot act | none | no |
| `package_install.go:152` | `StatusNotFound` | device not found | user cannot act | none | no |
| `package_install.go:156` | `StatusInternalServerError` | could not start the install | user cannot act | none | no |
| `package_install.go:160` | `StatusBadRequest` | type the device name exactly to confirm the install | user can act | none | no |
| `package_install.go:167` | `StatusBadRequest` | acknowledge that the package's install scripts run as root on the device | user can act | none | no |
| `package_install.go:173` | `StatusNotFound` | package source not found or not confirmed | user cannot act | none | no |
| `package_install.go:177` | `StatusInternalServerError` | could not start the install | user cannot act | none | no |
| `package_install.go:182` | `StatusInternalServerError` | could not start the install | user cannot act | none | no |
| `package_install.go:186` | `StatusConflict` | `busy` | user cannot act | none | no |
| `package_install.go:194` | `StatusInternalServerError` | could not start the install | user cannot act | none | no |
| `package_install.go:220` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_install.go:229` | `StatusInternalServerError` | could not list package installs | user cannot act | none | no |
| `package_install.go:237` | `StatusInternalServerError` | could not list package installs | user cannot act | none | no |
| `package_reinstall.go:150` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_reinstall.go:158` | `status` | `msg` | user cannot act | none | no |
| `package_reinstall_batch.go:109` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_reinstall_batch.go:117` | `StatusBadRequest` | invalid reinstall request | user cannot act | none | no |
| `package_reinstall_batch.go:124` | `status` | `msg` | user cannot act | none | no |
| `package_reinstall_batch.go:134` | `StatusConflict` | no missing package has a confirmed source that fits this device | user cannot act | none | no |
| `package_reinstall_batch.go:138` | `StatusConflict` | the list of packages changed since you opened this; reload it and confirm again | user can act | none | no |
| `package_reinstall_batch.go:142` | `StatusConflict` | too many packages to reinstall in one go; install them one at a time | user can act | none | no |
| `package_reinstall_batch.go:148` | `StatusInternalServerError` | could not start the reinstall | user cannot act | none | no |
| `package_reinstall_batch.go:155` | `StatusNotFound` | device not found | user cannot act | none | no |
| `package_reinstall_batch.go:159` | `StatusInternalServerError` | could not start the reinstall | user cannot act | none | no |
| `package_reinstall_batch.go:163` | `StatusBadRequest` | type the device name exactly to confirm the reinstall | user can act | none | no |
| `package_reinstall_batch.go:167` | `StatusBadRequest` | acknowledge that the packages' install scripts run as root on the device | user can act | none | no |
| `package_reinstall_batch.go:172` | `StatusInternalServerError` | could not start the reinstall | user cannot act | none | no |
| `package_reinstall_batch.go:176` | `StatusConflict` | `busy` | user cannot act | none | no |
| `package_reinstall_batch.go:191` | `StatusInternalServerError` | could not start the reinstall | user cannot act | none | no |
| `package_reinstall_batch.go:293` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_reinstall_batch.go:302` | `StatusInternalServerError` | could not list reinstalls | user cannot act | none | no |
| `package_reinstall_batch.go:310` | `StatusInternalServerError` | could not list reinstalls | user cannot act | none | no |
| `package_remove.go:134` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_remove.go:142` | `StatusBadRequest` | invalid removal request | user cannot act | none | no |
| `package_remove.go:146` | `StatusBadRequest` | enter a valid package name and repeat it exactly to confirm removal | user can act | none | no |
| `package_remove.go:150` | `StatusBadRequest` | explicitly set apply_now to true to authorize immediate removal | user can act | none | no |
| `package_remove.go:154` | `StatusBadRequest` | acknowledge that package removal scripts may run as root on the device | user cannot act | none | no |
| `package_remove.go:160` | `StatusInternalServerError` | could not start package removal | user cannot act | none | no |
| `package_remove.go:167` | `StatusNotFound` | device not found | user cannot act | none | no |
| `package_remove.go:171` | `StatusInternalServerError` | could not start package removal | user cannot act | none | no |
| `package_remove.go:175` | `StatusBadRequest` | type the device name exactly to confirm package removal | user can act | none | no |
| `package_remove.go:183` | `StatusInternalServerError` | could not start package removal | user cannot act | none | no |
| `package_remove.go:188` | `StatusConflict` | `busy` | user cannot act | none | no |
| `package_remove.go:202` | `StatusInternalServerError` | could not start package removal and record audit event | user cannot act | none | no |
| `package_remove.go:212` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_remove.go:221` | `StatusInternalServerError` | could not list package removals | user cannot act | none | no |
| `package_remove.go:229` | `StatusInternalServerError` | could not list package removals | user cannot act | none | no |
| `package_remove.go:235` | `StatusInternalServerError` | could not list package removals | user cannot act | none | no |
| `package_sets.go:156` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_sets.go:164` | `StatusInternalServerError` | could not load the package set | user cannot act | none | no |
| `package_sets.go:168` | `StatusNotFound` | device not found | user cannot act | none | no |
| `package_sets.go:173` | `StatusInternalServerError` | could not load the package set | user cannot act | none | no |
| `package_sets.go:182` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `package_sets.go:190` | `StatusBadRequest` | invalid package set | user can act | none | no |
| `package_sets.go:195` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `package_sets.go:201` | `StatusInternalServerError` | could not save the package set | user cannot act | none | no |
| `package_sets.go:207` | `StatusNotFound` | device or confirmed package source not found | user cannot act | none | no |
| `package_sets.go:209` | `StatusBadRequest` | invalid package set: | user can act | none | no |
| `package_sets.go:211` | `StatusInternalServerError` | could not save the package set | user cannot act | none | no |
| `package_sets.go:217` | `StatusInternalServerError` | could not save the package set | user cannot act | none | no |
| `package_sets.go:222` | `StatusInternalServerError` | package set was saved but could not be reloaded | user cannot act | none | no |
| `package_sets.go:317` | `StatusBadRequest` | invalid device or revision | user cannot act | none | no |
| `package_sets.go:326` | `StatusInternalServerError` | could not restore the package set | user cannot act | none | no |
| `package_sets.go:334` | `StatusNotFound` | package set revision not found | user cannot act | none | no |
| `package_sets.go:338` | `StatusInternalServerError` | could not restore the package set | user cannot act | none | no |
| `package_sets.go:345` | `StatusNotFound` | package set revision not found | user cannot act | none | no |
| `package_sets.go:349` | `StatusInternalServerError` | could not restore the package set | user cannot act | none | no |
| `package_sets.go:356` | `StatusInternalServerError` | could not restore the package set | user cannot act | none | no |
| `package_sets.go:372` | `StatusInternalServerError` | could not restore the package set | user cannot act | none | no |
| `package_sets.go:377` | `StatusConflict` | the selected revision is no longer valid | user cannot act | none | no |
| `package_sets.go:383` | `StatusConflict` | a package source in that revision is no longer available | user cannot act | none | no |
| `package_sets.go:385` | `StatusInternalServerError` | could not restore the package set | user cannot act | none | no |
| `package_sets.go:391` | `StatusInternalServerError` | could not restore the package set | user cannot act | none | no |
| `package_sets.go:396` | `StatusInternalServerError` | package set was restored but could not be reloaded | user cannot act | none | no |
| `package_sources.go:239` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `package_sources.go:247` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `package_sources.go:252` | `StatusBadRequest` | `err.Error()` | user cannot act | none | no |
| `package_sources.go:256` | `StatusBadGateway` | `err.Error()` | user cannot act | none | no |
| `package_sources.go:261` | `StatusUnsupportedMediaType` | upload a file or send a JSON link | user can act | JSON | no |
| `package_sources.go:266` | `StatusUnprocessableEntity` | `err.Error()` | user cannot act | none | no |
| `package_sources.go:275` | `StatusInternalServerError` | could not register the package | user cannot act | none | no |
| `package_sources.go:282` | `StatusInternalServerError` | could not register the package | user cannot act | none | no |
| `package_sources.go:292` | `StatusInternalServerError` | could not register the package | user cannot act | none | no |
| `package_sources.go:297` | `StatusInternalServerError` | could not register the package | user cannot act | none | no |
| `package_sources.go:303` | `StatusInternalServerError` | could not register the package | user cannot act | none | no |
| `package_sources.go:307` | `StatusConflict` | too many package sources are stored; delete unused ones first | user can act | none | no |
| `package_sources.go:322` | `StatusInternalServerError` | could not register the package | user cannot act | none | no |
| `package_sources.go:350` | `StatusBadRequest` | invalid package source | user cannot act | none | no |
| `package_sources.go:355` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `package_sources.go:360` | `StatusInternalServerError` | could not confirm the package | user cannot act | none | no |
| `package_sources.go:370` | `StatusNotFound` | package source not found | user cannot act | none | no |
| `package_sources.go:374` | `StatusInternalServerError` | could not confirm the package | user cannot act | none | no |
| `package_sources.go:379` | `StatusConflict` | this package source is already confirmed | user cannot act | none | no |
| `package_sources.go:382` | `StatusConflict` | this review expired; register the package again | user cannot act | none | no |
| `package_sources.go:385` | `StatusBadRequest` | the SHA-256 does not match the file under review | user cannot act | SHA-256 | no |
| `package_sources.go:393` | `StatusConflict` | this exact file is already registered | user cannot act | none | no |
| `package_sources.go:396` | `StatusInternalServerError` | could not confirm the package | user cannot act | none | no |
| `package_sources.go:411` | `StatusInternalServerError` | could not confirm the package | user cannot act | none | no |
| `package_sources.go:428` | `StatusInternalServerError` | could not load package sources | user cannot act | none | no |
| `package_sources.go:436` | `StatusInternalServerError` | could not load package sources | user cannot act | none | no |
| `package_sources.go:442` | `StatusInternalServerError` | could not load package sources | user cannot act | none | no |
| `package_sources.go:455` | `StatusBadRequest` | invalid package source | user cannot act | none | no |
| `package_sources.go:460` | `StatusInternalServerError` | could not delete the package source | user cannot act | none | no |
| `package_sources.go:467` | `StatusNotFound` | package source not found | user cannot act | none | no |
| `package_sources.go:471` | `StatusInternalServerError` | could not delete the package source | user cannot act | none | no |
| `package_sources.go:477` | `StatusInternalServerError` | could not delete the package source | user cannot act | none | no |
| `package_sources.go:483` | `StatusInternalServerError` | could not delete the package source | user cannot act | none | no |
| `package_sources.go:487` | `StatusConflict` | this package source is pinned by a desired package set revision | user can act | none | no |
| `package_sources.go:498` | `StatusInternalServerError` | could not delete the package source | user cannot act | none | no |
| `package_sources.go:502` | `StatusConflict` | this is the last confirmed source used by a desired package set | user can act | none | no |
| `package_sources.go:516` | `StatusConflict` | this package source is still referenced by a desired package set | user can act | none | no |
| `package_sources.go:519` | `StatusInternalServerError` | could not delete the package source | user cannot act | none | no |
| `package_update.go:90` | `StatusBadRequest` | invalid package source | user cannot act | none | no |
| `package_update.go:96` | `StatusNotFound` | package source not found | user cannot act | none | no |
| `package_update.go:100` | `StatusConflict` | confirm this package source before checking it for updates | user can act | none | no |
| `package_update.go:105` | `StatusUnprocessableEntity` | `err.Error()` | user cannot act | none | no |
| `package_update.go:110` | `StatusBadGateway` | `err.Error()` | user cannot act | none | no |
| `package_update.go:119` | `StatusUnprocessableEntity` | the newer release's file name cannot be worked out; paste its link instead | user cannot act | none | no |
| `permissions.go:272` | `StatusUnauthorized` | authentication required | user cannot act | none | no |
| `permissions.go:276` | `StatusForbidden` | insufficient role for this action | user cannot act | none | no |
| `radius_cert.go:251` | `StatusInternalServerError` | could not load the RADIUS certificate | user cannot act | RADIUS | no |
| `radius_cert.go:255` | `StatusNotFound` | RADIUS has not been enabled yet, so there is no certificate | user cannot act | RADIUS | no |
| `radius_profile.go:104` | `StatusBadRequest` | ssid must be 1-32 bytes of printable text | user cannot act | SSID | no |
| `radius_profile.go:109` | `StatusBadRequest` | username is not a valid Wi-Fi username | user cannot act | none | no |
| `radius_profile.go:114` | `StatusInternalServerError` | could not load the RADIUS certificate | user cannot act | RADIUS | no |
| `radius_profile.go:118` | `StatusNotFound` | RADIUS has not been enabled yet, so there is no certificate | user cannot act | RADIUS | no |
| `reservation_undo.go:83` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `reservation_undo.go:91` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `reservation_undo.go:110` | `StatusConflict` | this change cannot be undone (not applied, already undone, itself an undo, replaced by a later change, or too old) | user cannot act | none | no |
| `reservation_undo.go:114` | `StatusInternalServerError` | could not load the change | user cannot act | none | no |
| `reservation_undo.go:119` | `StatusConflict` | `why` | user cannot act | none | no |
| `roaming_learned_api.go:23` | `StatusInternalServerError` | could not build learned roaming settings | user cannot act | none | no |
| `roaming_profile_runs.go:113` | `StatusInternalServerError` | could not load roaming profile history | user cannot act | none | no |
| `roaming_profile_runs.go:240` | `StatusBadRequest` | choose a Wi-Fi network name | user can act | none | no |
| `roaming_profile_runs.go:249` | `StatusInternalServerError` | could not read the excluded networks | user cannot act | none | no |
| `roaming_profile_runs.go:252` | `StatusConflict` | You chose never to add roaming to this network. Allow roaming for it again first. | user can act | none | no |
| `roaming_profile_runs.go:258` | `StatusInternalServerError` | could not start the roaming profile preview | user cannot act | none | no |
| `roaming_profile_runs.go:379` | `StatusBadRequest` | invalid roaming profile request | user cannot act | none | no |
| `roaming_profile_runs.go:383` | `StatusBadRequest` | confirm that each access point's Wi-Fi restarts briefly and devices reconnect | user can act | none | no |
| `roaming_profile_runs.go:389` | `status` | `msg` | user cannot act | none | no |
| `roaming_profile_runs.go:572` | `StatusBadRequest` | invalid roaming profile request | user cannot act | none | no |
| `roaming_profile_runs.go:576` | `StatusBadRequest` | confirm that each access point's Wi-Fi restarts briefly and devices reconnect | user can act | none | no |
| `roaming_profile_runs.go:588` | `status` | `msg` | user cannot act | none | no |
| `room_presence.go:452` | `StatusBadRequest` | to must be an RFC 3339 time | user cannot act | none | no |
| `room_presence.go:459` | `StatusBadRequest` | from must be an RFC 3339 time | user cannot act | none | no |
| `room_presence.go:464` | `StatusBadRequest` | the range must be positive and at most 30 days | user cannot act | none | no |
| `room_presence.go:469` | `StatusBadRequest` | invalid client ID | user cannot act | none | no |
| `room_presence.go:474` | `StatusInternalServerError` | could not load room stays | user cannot act | none | no |
| `settings_undo.go:52` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `settings_undo.go:60` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `settings_undo.go:70` | `StatusConflict` | this change cannot be undone (not applied, not made in the editor, already undone, replaced by a later change, or too old) | user cannot act | none | no |
| `settings_undo.go:74` | `StatusInternalServerError` | could not load the change | user cannot act | none | no |
| `settings_undo.go:79` | `StatusInternalServerError` | could not read the change | user cannot act | none | no |
| `settings_undo.go:85` | `status` | `msg` | user cannot act | none | no |
| `settings_view.go:69` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `settings_view.go:80` | `StatusNotFound` | device not found | user cannot act | none | no |
| `settings_view.go:83` | `StatusInternalServerError` | could not load the device | user cannot act | none | no |
| `settings_view.go:88` | `StatusInternalServerError` | the stored configuration could not be read | user cannot act | none | no |
| `settings_view.go:92` | `StatusNotFound` | No configuration has been read from this device yet. Use Refresh, or check that the device is reachable. | user can act | none | no |
| `setup_plan_api.go:60` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `setup_plan_api.go:65` | `StatusBadRequest` | invalid setup request | user cannot act | none | no |
| `setup_plan_api.go:70` | `StatusNotFound` | device not found | user cannot act | none | no |
| `setup_plan_api.go:75` | `StatusConflict` | give this device the role access point or router first | user cannot act | none | no |
| `setup_plan_api.go:80` | `StatusInternalServerError` | could not read the stored configuration | user cannot act | none | no |
| `setup_plan_api.go:84` | `StatusConflict` | read this device first: setup plans from what OpenManage has stored | user cannot act | none | no |
| `setup_plan_api.go:89` | `StatusInternalServerError` | could not read the stored packages | user cannot act | none | no |
| `shared_settings.go:176` | `StatusInternalServerError` | could not load shared settings | user cannot act | none | no |
| `shared_settings.go:181` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `shared_settings.go:210` | `StatusInternalServerError` | could not load shared settings | user cannot act | none | no |
| `shared_settings.go:215` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `shared_settings.go:264` | `StatusBadRequest` | invalid adopt request | user cannot act | none | no |
| `shared_settings.go:268` | `StatusBadRequest` | invalid device or setting | user cannot act | none | no |
| `shared_settings.go:273` | `StatusBadRequest` | no configuration snapshot is stored for this device yet | user cannot act | snapshot | no |
| `shared_settings.go:278` | `StatusBadRequest` | this setting cannot be shared | user cannot act | none | no |
| `shared_settings.go:283` | `StatusBadRequest` | this device does not have a value for that setting | user cannot act | none | no |
| `shared_settings.go:287` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `shared_settings.go:294` | `StatusInternalServerError` | could not adopt the device value | user cannot act | none | no |
| `shared_settings.go:313` | `StatusInternalServerError` | could not adopt the device value | user cannot act | none | no |
| `shared_settings.go:850` | `StatusInternalServerError` | could not load shared settings | user cannot act | none | no |
| `shared_settings.go:860` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `shared_settings.go:922` | `StatusBadRequest` | invalid shared setting request | user cannot act | none | no |
| `shared_settings.go:935` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `shared_settings.go:942` | `StatusInternalServerError` | could not save the shared setting | user cannot act | none | no |
| `shared_settings.go:951` | `StatusNotFound` | device not found | user cannot act | none | no |
| `shared_settings.go:965` | `StatusNotFound` | shared setting not found | user cannot act | none | no |
| `shared_settings.go:981` | `StatusInternalServerError` | could not save the shared setting | user cannot act | none | no |
| `shared_settings_runs.go:138` | `StatusInternalServerError` | could not load shared settings history | user cannot act | none | no |
| `shared_settings_runs.go:188` | `StatusBadRequest` | invalid preview request | user cannot act | none | no |
| `shared_settings_runs.go:193` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `shared_settings_runs.go:198` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `shared_settings_runs.go:209` | `StatusInternalServerError` | could not load shared settings | user cannot act | none | no |
| `shared_settings_runs.go:213` | `StatusBadRequest` | set at least one shared setting first | user can act | none | no |
| `shared_settings_runs.go:219` | `StatusInternalServerError` | could not start the shared settings preview | user cannot act | none | no |
| `shared_settings_runs.go:352` | `StatusBadRequest` | invalid shared settings request | user cannot act | none | no |
| `shared_settings_runs.go:360` | `StatusBadRequest` | invalid shared settings request | user cannot act | none | no |
| `shared_settings_runs.go:367` | `status` | `msg` | user cannot act | none | no |
| `shared_settings_runs.go:478` | `StatusBadRequest` | invalid shared settings request | user cannot act | none | no |
| `shared_settings_runs.go:489` | `status` | `msg` | user cannot act | none | no |
| `shared_wifi.go:162` | `StatusInternalServerError` | could not load shared Wi-Fi networks | user cannot act | none | no |
| `shared_wifi.go:183` | `StatusBadRequest` | invalid shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:187` | `StatusBadRequest` | SSID must be 1 to 32 printable characters | user cannot act | SSID | no |
| `shared_wifi.go:191` | `StatusBadRequest` | band must be 2g, 5g or 6g | user cannot act | none | no |
| `shared_wifi.go:197` | `StatusBadRequest` | only WPA2/WPA3 personal networks can be shared | user cannot act | none | no |
| `shared_wifi.go:202` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `shared_wifi.go:217` | `StatusBadRequest` | the passphrase must be 8 to 63 printable characters | user cannot act | none | no |
| `shared_wifi.go:222` | `StatusInternalServerError` | could not save the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:227` | `StatusConflict` | this network already has a passphrase; change it on the all-devices entry, or leave the passphrase blank for a scoped entry | user cannot act | none | no |
| `shared_wifi.go:232` | `StatusBadRequest` | the passphrase must be 8 to 63 printable characters | user cannot act | none | no |
| `shared_wifi.go:237` | `StatusInternalServerError` | could not save the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:244` | `StatusInternalServerError` | could not save the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:251` | `StatusNotFound` | device not found | user cannot act | none | no |
| `shared_wifi.go:274` | `StatusInternalServerError` | could not save the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:290` | `StatusBadRequest` | invalid shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:294` | `StatusBadRequest` | invalid shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:301` | `StatusInternalServerError` | could not remove the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:306` | `StatusInternalServerError` | could not remove the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:311` | `StatusInternalServerError` | could not remove the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:316` | `StatusInternalServerError` | could not remove the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:321` | `StatusInternalServerError` | could not remove the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:328` | `StatusInternalServerError` | could not remove the shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:345` | `StatusBadRequest` | invalid shared Wi-Fi preview | user cannot act | none | no |
| `shared_wifi.go:349` | `StatusBadRequest` | invalid shared Wi-Fi network | user cannot act | none | no |
| `shared_wifi.go:354` | `StatusInternalServerError` | could not load shared Wi-Fi networks | user cannot act | none | no |
| `shared_wifi.go:364` | `StatusBadRequest` | this shared Wi-Fi network has no passphrase yet | user cannot act | none | no |
| `shared_wifi.go:368` | `StatusInternalServerError` | could not open the shared passphrase | user cannot act | none | no |
| `shared_wifi.go:375` | `StatusInternalServerError` | could not start the shared Wi-Fi preview | user cannot act | none | no |
| `shared_wifi.go:535` | `StatusInternalServerError` | could not load shared Wi-Fi history | user cannot act | none | no |
| `shared_wifi.go:544` | `StatusInternalServerError` | could not load shared Wi-Fi history | user cannot act | none | no |
| `shared_wifi.go:574` | `StatusBadRequest` | invalid shared Wi-Fi run | user cannot act | none | no |
| `shared_wifi.go:582` | `StatusBadRequest` | tick the confirmation: clients on these networks will disconnect | user cannot act | none | no |
| `shared_wifi.go:588` | `StatusInternalServerError` | could not start the shared Wi-Fi run | user cannot act | none | no |
| `shared_wifi.go:595` | `StatusNotFound` | shared Wi-Fi run not found | user cannot act | none | no |
| `shared_wifi.go:599` | `StatusConflict` | this preview was already used or expired; preview again | user cannot act | none | no |
| `shared_wifi.go:611` | `StatusConflict` | no device needs this change; preview again | user cannot act | none | no |
| `shared_wifi.go:615` | `StatusInternalServerError` | could not start the shared Wi-Fi run | user cannot act | none | no |
| `shared_wifi.go:620` | `StatusInternalServerError` | could not start the shared Wi-Fi run | user cannot act | none | no |
| `shared_wifi.go:624` | `StatusInternalServerError` | could not start the shared Wi-Fi run | user cannot act | none | no |
| `shared_wifi.go:741` | `StatusInternalServerError` | could not load shared Wi-Fi networks | user cannot act | none | no |
| `shared_wifi.go:746` | `StatusInternalServerError` | could not load devices | user cannot act | none | no |
| `tidy_up.go:212` | `StatusInternalServerError` | could not check for leftovers | user cannot act | none | no |
| `tidy_up.go:236` | `StatusBadRequest` | invalid answer | user cannot act | none | no |
| `tidy_up.go:243` | `StatusInternalServerError` | could not save the answer | user cannot act | none | no |
| `tidy_up.go:253` | `StatusConflict` | this card has changed; reload and look again | user can act | none | no |
| `tidy_up.go:258` | `StatusInternalServerError` | could not save the answer | user cannot act | none | no |
| `tidy_up.go:276` | `StatusInternalServerError` | could not save the answer | user cannot act | none | no |
| `triage.go:216` | `StatusInternalServerError` | could not list devices | user cannot act | none | no |
| `triage.go:230` | `StatusNotFound` | check not found | user cannot act | none | no |
| `triage.go:237` | `StatusBadRequest` | invalid check request | user can act | none | no |
| `triage.go:242` | `status` | `msg` | user cannot act | none | no |
| `triage.go:251` | `StatusConflict` | a check is already running for that device | user can act | none | no |
| `triage.go:258` | `StatusInternalServerError` | could not start the check | user cannot act | none | no |
| `triage.go:302` | `StatusNotFound` | check not found or expired | user cannot act | none | no |
| `ui_prefs.go:38` | `StatusNotFound` | user not found | user cannot act | none | no |
| `ui_prefs.go:42` | `StatusInternalServerError` | could not load preferences | user cannot act | none | no |
| `ui_prefs.go:56` | `StatusBadRequest` | invalid preferences | user cannot act | none | no |
| `ui_prefs.go:65` | `StatusNotFound` | user not found | user cannot act | none | no |
| `ui_prefs.go:69` | `StatusInternalServerError` | could not save preferences | user cannot act | none | no |
| `usage.go:441` | `StatusBadRequest` | hours must be between 1 and 720 | user cannot act | none | no |
| `usage.go:449` | `StatusInternalServerError` | could not read usage | user cannot act | none | no |
| `usage.go:462` | `StatusInternalServerError` | could not read usage | user cannot act | none | no |
| `usage.go:474` | `StatusInternalServerError` | could not read usage | user cannot act | none | no |
| `usage.go:487` | `StatusInternalServerError` | could not read usage | user cannot act | none | no |
| `usage.go:503` | `StatusInternalServerError` | could not delete usage data | user cannot act | none | no |
| `usage.go:530` | `StatusInternalServerError` | could not delete usage data | user cannot act | none | no |
| `usage_clients.go:100` | `StatusBadRequest` | hours must be between 1 and 720 | user cannot act | none | no |
| `usage_clients.go:107` | `StatusInternalServerError` | could not read client usage | user cannot act | none | no |
| `usage_clients.go:116` | `StatusInternalServerError` | could not read client usage | user cannot act | none | no |
| `usage_clients.go:129` | `StatusInternalServerError` | could not read client usage | user cannot act | none | no |
| `usage_clients.go:136` | `StatusInternalServerError` | could not read client usage | user cannot act | none | no |
| `usage_devices.go:215` | `StatusBadRequest` | hours must be between 1 and 720 | user cannot act | none | no |
| `usage_devices.go:222` | `StatusInternalServerError` | could not read device usage | user cannot act | none | no |
| `users.go:58` | `StatusInternalServerError` | could not load users | user cannot act | none | no |
| `users.go:66` | `StatusInternalServerError` | could not read users | user cannot act | none | no |
| `users.go:72` | `StatusInternalServerError` | could not read users | user cannot act | none | no |
| `users.go:89` | `StatusBadRequest` | invalid user | user cannot act | none | no |
| `users.go:93` | `StatusBadRequest` | username must be 1-64 letters, digits, dots, dashes or underscores, starting with a letter or digit | user cannot act | none | no |
| `users.go:97` | `StatusBadRequest` | role must be admin, operator or readonly | user cannot act | none | no |
| `users.go:101` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `users.go:106` | `StatusInternalServerError` | could not create user | user cannot act | none | no |
| `users.go:115` | `StatusInternalServerError` | could not create user | user cannot act | none | no |
| `users.go:125` | `StatusConflict` | a user with that username already exists | user cannot act | none | no |
| `users.go:136` | `StatusInternalServerError` | could not create user | user cannot act | none | no |
| `users.go:165` | `StatusBadRequest` | invalid user ID | user cannot act | none | no |
| `users.go:174` | `StatusBadRequest` | request must set role or disabled | user can act | none | no |
| `users.go:178` | `StatusBadRequest` | role must be admin, operator or readonly | user cannot act | none | no |
| `users.go:188` | `StatusInternalServerError` | could not update user | user cannot act | none | no |
| `users.go:194` | `StatusInternalServerError` | could not update user | user cannot act | none | no |
| `users.go:200` | `StatusNotFound` | user not found | user cannot act | none | no |
| `users.go:204` | `StatusInternalServerError` | could not update user | user cannot act | none | no |
| `users.go:216` | `StatusConflict` | at least one active administrator must remain | user cannot act | none | no |
| `users.go:235` | `StatusInternalServerError` | could not update user | user cannot act | none | no |
| `users.go:249` | `StatusBadRequest` | invalid user ID | user cannot act | none | no |
| `users.go:257` | `StatusBadRequest` | invalid password request | user cannot act | none | no |
| `users.go:261` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `users.go:270` | `StatusNotFound` | user not found | user cannot act | none | no |
| `users.go:273` | `StatusInternalServerError` | could not reset password | user cannot act | none | no |
| `users.go:284` | `StatusUnauthorized` | authentication required | user cannot act | none | no |
| `users.go:292` | `StatusBadRequest` | invalid password request | user cannot act | none | no |
| `users.go:296` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `users.go:307` | `StatusInternalServerError` | could not change password | user cannot act | none | no |
| `users.go:352` | `StatusInternalServerError` | could not verify password | user cannot act | none | no |
| `users.go:357` | `StatusForbidden` | `wrongMessage` | user cannot act | none | no |
| `vlan_ap_apply.go:118` | `StatusBadRequest` | router_run_id and ap_device_id are required | user cannot act | none | no |
| `vlan_ap_apply.go:123` | `StatusNotFound` | router apply not found | user cannot act | none | no |
| `vlan_ap_apply.go:127` | `StatusInternalServerError` | could not load the router apply | user cannot act | none | no |
| `vlan_ap_apply.go:131` | `StatusConflict` | apply the router first; this router run is not applied | user cannot act | none | no |
| `vlan_ap_apply.go:136` | `status` | `msg` | user cannot act | none | no |
| `vlan_ap_apply.go:152` | `StatusNotFound` | router or access point not found | user cannot act | none | no |
| `vlan_ap_apply.go:156` | `StatusConflict` | the router does not carry this VLAN; apply the router first | user cannot act | VLAN | no |
| `vlan_ap_apply.go:162` | `StatusConflict` | the router does not carry this VLAN interface; apply the router first | user cannot act | VLAN | no |
| `vlan_ap_apply.go:166` | `StatusBadRequest` | the access point has no LAN bridge | user cannot act | none | no |
| `vlan_ap_apply.go:170` | `StatusConflict` | the access point already carries this VLAN; undo that AP run first or choose another VLAN | user can act | VLAN | no |
| `vlan_ap_apply.go:175` | `StatusBadRequest` | no wired trunk port was found on this access point | user cannot act | none | no |
| `vlan_ap_apply.go:182` | `StatusBadRequest` | `apPlan.Reason` | user cannot act | none | no |
| `vlan_ap_apply.go:186` | `StatusConflict` | this access point already carries the VLAN | user cannot act | VLAN | no |
| `vlan_ap_apply.go:191` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `vlan_ap_apply.go:196` | `StatusBadRequest` | the access-point plan contains a non-network operation | user cannot act | none | no |
| `vlan_ap_apply.go:215` | `StatusInternalServerError` | could not save the AP apply preview | user cannot act | none | no |
| `vlan_ap_apply.go:239` | `StatusBadRequest` | invalid AP apply id | user cannot act | none | no |
| `vlan_ap_apply.go:244` | `StatusNotFound` | AP apply preview not found | user cannot act | none | no |
| `vlan_ap_apply.go:248` | `StatusInternalServerError` | could not load the AP apply preview | user cannot act | none | no |
| `vlan_ap_apply.go:253` | `StatusConflict` | this AP change is not applied | user cannot act | none | no |
| `vlan_ap_apply.go:258` | `StatusConflict` | this AP preview is no longer runnable | user cannot act | none | no |
| `vlan_ap_apply.go:262` | `StatusConflict` | this AP preview expired; preview again | user cannot act | none | no |
| `vlan_ap_apply.go:268` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_ap_apply.go:276` | `StatusConflict` | the access point configuration changed since this preview; preview again | user cannot act | none | no |
| `vlan_ap_apply.go:284` | `StatusConflict` | this change has no recorded operations to run | user cannot act | none | no |
| `vlan_ap_apply.go:293` | `StatusInternalServerError` | could not start the AP change | user cannot act | none | no |
| `vlan_ap_apply.go:299` | `StatusInternalServerError` | could not start the AP change | user cannot act | none | no |
| `vlan_ap_apply.go:303` | `StatusInternalServerError` | could not start the AP change | user cannot act | none | no |
| `vlan_ap_apply.go:306` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_ap_apply.go:311` | `StatusInternalServerError` | could not start the AP change | user cannot act | none | no |
| `vlan_ap_apply.go:315` | `StatusConflict` | another access-point apply is running | user cannot act | none | no |
| `vlan_ap_apply.go:321` | `StatusConflict` | another access-point apply is running | user cannot act | none | no |
| `vlan_ap_apply.go:324` | `StatusInternalServerError` | could not start the AP change | user cannot act | none | no |
| `vlan_ap_apply.go:330` | `StatusInternalServerError` | could not record the AP change | user cannot act | none | no |
| `vlan_ap_apply.go:334` | `StatusInternalServerError` | could not start the AP change | user cannot act | none | no |
| `vlan_ap_apply.go:382` | `StatusInternalServerError` | could not load AP applies | user cannot act | none | no |
| `vlan_ap_apply.go:390` | `StatusInternalServerError` | could not read AP applies | user cannot act | none | no |
| `vlan_ap_apply.go:396` | `StatusInternalServerError` | could not read AP applies | user cannot act | none | no |
| `vlan_apply.go:435` | `StatusBadRequest` | invalid apply preview request | user cannot act | none | no |
| `vlan_apply.go:440` | `status` | `msg` | user cannot act | none | no |
| `vlan_apply.go:448` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `vlan_apply.go:452` | `StatusBadRequest` | the plan has blockers; fix them before applying | user can act | none | no |
| `vlan_apply.go:462` | `StatusBadRequest` | the plan has no router changes to apply | user cannot act | none | no |
| `vlan_apply.go:466` | `StatusBadRequest` | the router part of this plan is blocked; fix it before applying | user can act | none | no |
| `vlan_apply.go:471` | `StatusBadRequest` | the router part of this plan is blocked: | user cannot act | none | no |
| `vlan_apply.go:477` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `vlan_apply.go:487` | `StatusInternalServerError` | could not read the router configuration | user cannot act | none | no |
| `vlan_apply.go:505` | `StatusInternalServerError` | could not save the apply preview | user cannot act | none | no |
| `vlan_apply.go:531` | `StatusBadRequest` | invalid apply id | user cannot act | none | no |
| `vlan_apply.go:536` | `StatusNotFound` | apply preview not found | user cannot act | none | no |
| `vlan_apply.go:540` | `StatusInternalServerError` | could not load the apply preview | user cannot act | none | no |
| `vlan_apply.go:545` | `StatusConflict` | this change is not applied | user cannot act | none | no |
| `vlan_apply.go:550` | `StatusConflict` | this preview is no longer runnable | user cannot act | none | no |
| `vlan_apply.go:554` | `StatusConflict` | this preview expired; preview again | user cannot act | none | no |
| `vlan_apply.go:560` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_apply.go:568` | `StatusConflict` | the router configuration changed since this preview; preview again | user cannot act | none | no |
| `vlan_apply.go:580` | `StatusConflict` | this change has no recorded operations to run | user cannot act | none | no |
| `vlan_apply.go:585` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_apply.go:591` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `vlan_apply.go:597` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `vlan_apply.go:601` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `vlan_apply.go:604` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_apply.go:609` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `vlan_apply.go:613` | `StatusConflict` | another router apply is running | user cannot act | none | no |
| `vlan_apply.go:619` | `StatusConflict` | another router apply is running | user cannot act | none | no |
| `vlan_apply.go:622` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `vlan_apply.go:628` | `StatusInternalServerError` | could not record the change | user cannot act | none | no |
| `vlan_apply.go:632` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `vlan_apply.go:680` | `StatusInternalServerError` | could not load applies | user cannot act | none | no |
| `vlan_apply.go:688` | `StatusInternalServerError` | could not read applies | user cannot act | none | no |
| `vlan_apply.go:694` | `StatusInternalServerError` | could not read applies | user cannot act | none | no |
| `vlan_discovery.go:735` | `status` | `msg` | user cannot act | none | no |
| `vlan_discovery.go:740` | `StatusInternalServerError` | could not read the stored network state | user cannot act | none | no |
| `vlan_discovery.go:758` | `status` | `msg` | user cannot act | none | no |
| `vlan_discovery.go:771` | `StatusInternalServerError` | could not read the stored network state | user cannot act | none | no |
| `vlan_path.go:474` | `StatusBadRequest` | invalid path test request | user cannot act | none | no |
| `vlan_path.go:479` | `status` | `msg` | user cannot act | none | no |
| `vlan_path.go:487` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `vlan_path.go:506` | `StatusInternalServerError` | could not save the path test preview | user cannot act | none | no |
| `vlan_path.go:520` | `StatusBadRequest` | invalid test id | user cannot act | none | no |
| `vlan_path.go:525` | `StatusNotFound` | path test not found | user cannot act | none | no |
| `vlan_path.go:529` | `StatusInternalServerError` | could not load the path test | user cannot act | none | no |
| `vlan_path.go:533` | `StatusConflict` | this test is not a fresh preview | user cannot act | none | no |
| `vlan_path.go:537` | `StatusConflict` | this preview expired; preview the path test again | user cannot act | none | no |
| `vlan_path.go:542` | `status` | `msg` | user cannot act | none | no |
| `vlan_path.go:550` | `StatusConflict` | the devices changed since the preview; preview again | user cannot act | none | no |
| `vlan_path.go:554` | `StatusConflict` | the router or access point changed since the preview; preview again | user cannot act | none | no |
| `vlan_path.go:558` | `StatusConflict` | a device config changed since the preview; preview again | user cannot act | none | no |
| `vlan_path.go:567` | `StatusConflict` | this test turns VLAN filtering on and off, and moves the device address to <bridge>.1; the address does not answer for a few seconds each time. Confirm that first | user can act | VLAN | no |
| `vlan_path.go:574` | `StatusInternalServerError` | could not start the path test | user cannot act | none | no |
| `vlan_path.go:586` | `StatusInternalServerError` | could not start the path test | user cannot act | none | no |
| `vlan_path.go:590` | `StatusInternalServerError` | could not start the path test | user cannot act | none | no |
| `vlan_path.go:593` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_path.go:599` | `StatusInternalServerError` | could not start the path test | user cannot act | none | no |
| `vlan_path.go:603` | `StatusConflict` | another path test is running | user cannot act | none | no |
| `vlan_path.go:609` | `StatusConflict` | another path test is running | user cannot act | none | no |
| `vlan_path.go:612` | `StatusInternalServerError` | could not start the path test | user cannot act | none | no |
| `vlan_path.go:617` | `StatusInternalServerError` | could not record the path test | user cannot act | none | no |
| `vlan_path.go:621` | `StatusInternalServerError` | could not start the path test | user cannot act | none | no |
| `vlan_path.go:666` | `StatusInternalServerError` | could not load path tests | user cannot act | none | no |
| `vlan_path.go:674` | `StatusInternalServerError` | could not read path tests | user cannot act | none | no |
| `vlan_path.go:680` | `StatusInternalServerError` | could not read path tests | user cannot act | none | no |
| `vlan_plan.go:1287` | `StatusBadRequest` | invalid plan request | user cannot act | none | no |
| `vlan_plan.go:1292` | `status` | `msg` | user cannot act | none | no |
| `vlan_plan.go:1300` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `vlan_ssid.go:169` | `StatusBadRequest` | invalid Wi-Fi mapping request | user cannot act | none | no |
| `vlan_ssid.go:173` | `StatusBadRequest` | the SSID must be 1 to 32 printable characters | user cannot act | SSID | no |
| `vlan_ssid.go:179` | `StatusNotFound` | AP apply not found | user cannot act | none | no |
| `vlan_ssid.go:183` | `StatusInternalServerError` | could not load the AP apply | user cannot act | none | no |
| `vlan_ssid.go:187` | `StatusConflict` | apply the VLAN on this access point first | user cannot act | VLAN | no |
| `vlan_ssid.go:192` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_ssid.go:199` | `StatusConflict` | the access point does not carry this VLAN interface; apply V5a first | user cannot act | VLAN | no |
| `vlan_ssid.go:206` | `StatusInternalServerError` | could not generate a passphrase | user cannot act | none | no |
| `vlan_ssid.go:210` | `StatusBadRequest` | the passphrase must be 8 to 63 printable characters | user cannot act | none | no |
| `vlan_ssid.go:216` | `StatusBadRequest` | `msg` | user cannot act | none | no |
| `vlan_ssid.go:234` | `StatusInternalServerError` | could not save the Wi-Fi mapping preview | user cannot act | none | no |
| `vlan_ssid.go:244` | `StatusInternalServerError` | could not save the Wi-Fi mapping preview | user cannot act | none | no |
| `vlan_ssid.go:250` | `StatusInternalServerError` | could not seal the passphrase | user cannot act | none | no |
| `vlan_ssid.go:255` | `StatusInternalServerError` | could not save the Wi-Fi mapping preview | user cannot act | none | no |
| `vlan_ssid.go:306` | `StatusBadRequest` | acknowledge that Wi-Fi clients may briefly reconnect | user can act | none | no |
| `vlan_ssid.go:311` | `StatusBadRequest` | invalid Wi-Fi mapping id | user cannot act | none | no |
| `vlan_ssid.go:316` | `StatusNotFound` | Wi-Fi mapping preview not found | user cannot act | none | no |
| `vlan_ssid.go:320` | `StatusInternalServerError` | could not load the Wi-Fi mapping | user cannot act | none | no |
| `vlan_ssid.go:325` | `StatusConflict` | this SSID is not applied | user cannot act | SSID | no |
| `vlan_ssid.go:330` | `StatusConflict` | this preview is no longer runnable | user cannot act | none | no |
| `vlan_ssid.go:335` | `StatusConflict` | this preview expired; preview again | user cannot act | none | no |
| `vlan_ssid.go:341` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_ssid.go:347` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_ssid.go:351` | `StatusConflict` | the access point configuration changed since the SSID was applied; remove it by hand or preview again | user can act | SSID | no |
| `vlan_ssid.go:356` | `StatusConflict` | the access point configuration changed since this preview; preview again | user cannot act | none | no |
| `vlan_ssid.go:364` | `StatusConflict` | this change has no recorded operations to run | user cannot act | none | no |
| `vlan_ssid.go:376` | `StatusConflict` | the sealed passphrase is missing; preview again | user cannot act | none | no |
| `vlan_ssid.go:381` | `StatusInternalServerError` | could not open the sealed passphrase | user cannot act | none | no |
| `vlan_ssid.go:392` | `StatusInternalServerError` | could not start the Wi-Fi change | user cannot act | none | no |
| `vlan_ssid.go:397` | `StatusInternalServerError` | could not start the Wi-Fi change | user cannot act | none | no |
| `vlan_ssid.go:401` | `StatusInternalServerError` | could not start the Wi-Fi change | user cannot act | none | no |
| `vlan_ssid.go:404` | `StatusConflict` | `msg` | user cannot act | none | no |
| `vlan_ssid.go:409` | `StatusInternalServerError` | could not start the Wi-Fi change | user cannot act | none | no |
| `vlan_ssid.go:413` | `StatusConflict` | another Wi-Fi mapping change is running | user cannot act | none | no |
| `vlan_ssid.go:424` | `StatusConflict` | another Wi-Fi mapping change is running | user cannot act | none | no |
| `vlan_ssid.go:427` | `StatusInternalServerError` | could not start the Wi-Fi change | user cannot act | none | no |
| `vlan_ssid.go:431` | `StatusConflict` | this Wi-Fi mapping changed; preview again | user cannot act | none | no |
| `vlan_ssid.go:437` | `StatusInternalServerError` | could not record the Wi-Fi change | user cannot act | none | no |
| `vlan_ssid.go:441` | `StatusInternalServerError` | could not start the Wi-Fi change | user cannot act | none | no |
| `vlan_ssid.go:500` | `StatusInternalServerError` | could not load SSID applies | user cannot act | SSID | no |
| `vlan_ssid.go:508` | `StatusInternalServerError` | could not read SSID applies | user cannot act | SSID | no |
| `vlan_ssid.go:514` | `StatusInternalServerError` | could not read SSID applies | user cannot act | SSID | no |
| `wifi_advisor_api.go:27` | `StatusInternalServerError` | could not build roaming suggestions | user cannot act | none | no |
| `wifi_advisor_api.go:33` | `StatusInternalServerError` | could not build roaming suggestions | user cannot act | none | no |
| `wifi_advisor_apply.go:69` | `StatusInternalServerError` | could not build the radio plan | user cannot act | none | no |
| `wifi_advisor_apply.go:75` | `StatusInternalServerError` | could not read device roles | user cannot act | none | no |
| `wifi_advisor_apply.go:82` | `StatusInternalServerError` | could not read device roles | user cannot act | none | no |
| `wifi_advisor_apply.go:89` | `StatusInternalServerError` | could not read device roles | user cannot act | none | no |
| `wifi_calibration.go:165` | `StatusInternalServerError` | could not load calibration | user cannot act | none | no |
| `wifi_calibration.go:171` | `StatusInternalServerError` | could not load calibration | user cannot act | none | no |
| `wifi_calibration.go:178` | `StatusInternalServerError` | could not load calibration | user cannot act | none | no |
| `wifi_calibration.go:184` | `StatusInternalServerError` | could not load calibration | user cannot act | none | no |
| `wifi_calibration.go:209` | `StatusBadRequest` | request must name a device and a room | user can act | none | no |
| `wifi_calibration.go:214` | `StatusInternalServerError` | could not calibrate the room | user cannot act | none | no |
| `wifi_calibration.go:219` | `StatusNotFound` | room not found | user cannot act | none | no |
| `wifi_calibration.go:224` | `StatusBadRequest` | request must name a device and a room | user can act | none | no |
| `wifi_calibration.go:229` | `StatusInternalServerError` | could not calibrate the room | user cannot act | none | no |
| `wifi_calibration.go:233` | `StatusConflict` | at least two access points must hear this device right now; install usteer on your access points and wait for the next poll | user can act | none | no |
| `wifi_calibration.go:240` | `StatusInternalServerError` | could not calibrate the room | user cannot act | none | no |
| `wifi_calibration.go:256` | `StatusInternalServerError` | could not calibrate the room | user cannot act | none | no |
| `wifi_calibration.go:305` | `StatusBadRequest` | invalid room | user cannot act | none | no |
| `wifi_calibration.go:311` | `StatusInternalServerError` | could not reset calibration | user cannot act | none | no |
| `wifi_calibration.go:323` | `StatusInternalServerError` | could not reset calibration | user cannot act | none | no |
| `wifi_clients.go:828` | `StatusInternalServerError` | could not load Wi-Fi clients | user cannot act | none | no |
| `wifi_clients.go:842` | `StatusBadRequest` | invalid client ID | user cannot act | none | no |
| `wifi_clients.go:852` | `StatusBadRequest` | request must set label, hidden or pinned_room_id | user can act | none | no |
| `wifi_clients.go:858` | `StatusBadRequest` | label must be at most 60 characters | user cannot act | none | no |
| `wifi_clients.go:866` | `StatusInternalServerError` | could not update Wi-Fi client | user cannot act | none | no |
| `wifi_clients.go:873` | `StatusNotFound` | client not found | user cannot act | none | no |
| `wifi_clients.go:878` | `StatusBadRequest` | room not found on the floor plan | user cannot act | none | no |
| `wifi_clients.go:895` | `StatusInternalServerError` | could not update Wi-Fi client | user cannot act | none | no |
| `wifi_clients.go:909` | `StatusInternalServerError` | could not clear Wi-Fi client data | user cannot act | none | no |
| `wifi_clients.go:926` | `StatusInternalServerError` | could not clear Wi-Fi client data | user cannot act | none | no |
| `wifi_clients.go:950` | `StatusBadRequest` | limit must be between 1 and 200 | user cannot act | none | no |
| `wifi_clients.go:957` | `StatusBadRequest` | invalid client ID | user cannot act | none | no |
| `wifi_clients.go:966` | `StatusInternalServerError` | could not load Wi-Fi client history | user cannot act | none | no |
| `wifi_clients.go:974` | `StatusInternalServerError` | could not load Wi-Fi client history | user cannot act | none | no |
| `wifi_clients.go:980` | `StatusInternalServerError` | could not load Wi-Fi client history | user cannot act | none | no |
| `wifi_consistency.go:333` | `status` | `msg` | user cannot act | none | no |
| `wifi_consistency.go:339` | `StatusInternalServerError` | could not read the excluded networks | user cannot act | none | no |
| `wifi_consistency.go:380` | `status` | `msg` | user cannot act | none | no |
| `wifi_consistency.go:391` | `StatusInternalServerError` | could not read the excluded networks | user cannot act | none | no |
| `wifi_optimize.go:290` | `StatusConflict` | a Wi-Fi preview is already being prepared | user cannot act | none | no |
| `wifi_optimize.go:294` | `StatusInternalServerError` | could not start the optimize preview | user cannot act | none | no |
| `wifi_optimize.go:308` | `StatusBadRequest` | invalid optimize run | user cannot act | none | no |
| `wifi_optimize.go:313` | `StatusNotFound` | optimize run not found | user cannot act | none | no |
| `wifi_optimize.go:317` | `StatusInternalServerError` | could not read the optimize run | user cannot act | none | no |
| `wifi_optimize.go:330` | `StatusInternalServerError` | could not load optimize runs | user cannot act | none | no |
| `wifi_optimize.go:338` | `StatusInternalServerError` | could not load optimize runs | user cannot act | none | no |
| `wifi_optimize.go:345` | `StatusInternalServerError` | could not load optimize runs | user cannot act | none | no |
| `wifi_optimize.go:352` | `StatusInternalServerError` | could not load optimize runs | user cannot act | none | no |
| `wifi_optimize_apply.go:68` | `StatusBadRequest` | invalid Wi-Fi change request | user cannot act | none | no |
| `wifi_optimize_apply.go:72` | `StatusBadRequest` | confirm that each changed access point drops Wi-Fi briefly and devices reconnect | user can act | none | no |
| `wifi_optimize_apply.go:76` | `StatusBadRequest` | choose between 1 and 50 changes | user can act | none | no |
| `wifi_optimize_apply.go:92` | `StatusNotFound` | optimize run not found | user cannot act | none | no |
| `wifi_optimize_apply.go:95` | `StatusInternalServerError` | could not read the optimize run | user cannot act | none | no |
| `wifi_optimize_apply.go:102` | `StatusBadRequest` | some selected changes are no longer available; preview again | user cannot act | none | no |
| `wifi_optimize_apply.go:109` | `StatusBadRequest` | some selected changes are not in this preview | user cannot act | none | no |
| `wifi_optimize_apply.go:114` | `status` | `msg` | user cannot act | none | no |
| `wifi_optimize_apply.go:124` | `StatusConflict` | `detail` | user cannot act | none | no |
| `wifi_optimize_apply.go:130` | `StatusInternalServerError` | could not start the Wi-Fi change | user cannot act | none | no |
| `wifi_optimize_apply.go:144` | `StatusBadRequest` | invalid undo request | user can act | none | no |
| `wifi_optimize_apply.go:148` | `StatusBadRequest` | confirm that each changed access point drops Wi-Fi briefly and devices reconnect | user can act | none | no |
| `wifi_optimize_apply.go:152` | `StatusConflict` | an automatic channel check is running; try again when it finishes | user can act | none | no |
| `wifi_optimize_apply.go:156` | `StatusConflict` | another Wi-Fi change is running | user cannot act | none | no |
| `wifi_optimize_apply.go:163` | `StatusConflict` | another Wi-Fi change is running | user cannot act | none | no |
| `wifi_optimize_apply.go:167` | `StatusInternalServerError` | could not start the undo | user cannot act | none | no |
| `wifi_optimize_apply.go:171` | `StatusConflict` | this change cannot be undone now | user cannot act | none | no |
| `wifi_optimize_apply.go:178` | `StatusInternalServerError` | could not start the undo | user cannot act | none | no |
| `wifi_package_upgrade_api.go:71` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `wifi_package_upgrade_api.go:81` | `StatusNotFound` | device not found | user cannot act | none | no |
| `wifi_package_upgrade_api.go:84` | `StatusInternalServerError` | could not read the device | user cannot act | none | no |
| `wifi_package_upgrade_api.go:87` | `StatusUnprocessableEntity` | `wifiRouterRefusal` | user cannot act | none | no |
| `wifi_package_upgrade_api.go:93` | `status` | `msg` | user cannot act | none | no |
| `wifi_package_upgrade_api.go:104` | `StatusBadGateway` | `msg` | user cannot act | none | no |
| `wifi_package_upgrade_api.go:114` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `wifi_package_upgrade_api.go:122` | `StatusBadRequest` | invalid upgrade request | user cannot act | none | no |
| `wifi_package_upgrade_api.go:126` | `StatusBadRequest` | explicitly set apply_now to true to authorize replacing the Wi-Fi package now | user can act | none | no |
| `wifi_package_upgrade_api.go:130` | `StatusBadRequest` | acknowledge that Wi-Fi restarts on this access point and its clients reconnect | user can act | none | no |
| `wifi_package_upgrade_api.go:136` | `StatusInternalServerError` | could not start the Wi-Fi package upgrade | user cannot act | none | no |
| `wifi_package_upgrade_api.go:143` | `StatusNotFound` | device not found | user cannot act | none | no |
| `wifi_package_upgrade_api.go:147` | `StatusInternalServerError` | could not start the Wi-Fi package upgrade | user cannot act | none | no |
| `wifi_package_upgrade_api.go:151` | `StatusUnprocessableEntity` | `wifiRouterRefusal` | user cannot act | none | no |
| `wifi_package_upgrade_api.go:155` | `StatusBadRequest` | type the device name exactly to confirm the Wi-Fi package upgrade | user can act | none | no |
| `wifi_package_upgrade_api.go:160` | `StatusInternalServerError` | could not start the Wi-Fi package upgrade | user cannot act | none | no |
| `wifi_package_upgrade_api.go:165` | `StatusConflict` | `busy` | user cannot act | none | no |
| `wifi_package_upgrade_api.go:179` | `StatusInternalServerError` | could not start the Wi-Fi package upgrade and record audit event | user cannot act | none | no |
| `wifi_package_upgrade_api.go:189` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `wifi_package_upgrade_api.go:198` | `StatusInternalServerError` | could not list Wi-Fi package upgrades | user cannot act | none | no |
| `wifi_package_upgrade_api.go:206` | `StatusInternalServerError` | could not list Wi-Fi package upgrades | user cannot act | none | no |
| `wifi_package_upgrade_api.go:212` | `StatusInternalServerError` | could not list Wi-Fi package upgrades | user cannot act | none | no |
| `wifi_package_upgrade_api.go:224` | `StatusBadRequest` | invalid request | user cannot act | none | no |
| `wifi_package_upgrade_api.go:233` | `StatusInternalServerError` | could not cancel the Wi-Fi package upgrade | user cannot act | none | no |
| `wifi_package_upgrade_api.go:240` | `StatusInternalServerError` | could not cancel the Wi-Fi package upgrade | user cannot act | none | no |
| `wifi_package_upgrade_api.go:244` | `StatusConflict` | this upgrade can no longer be cancelled: it has finished or its swap has started | user cannot act | none | no |
| `wifi_package_upgrade_api.go:248` | `StatusInternalServerError` | could not record audit event | user cannot act | none | no |
| `wifi_package_upgrade_api.go:252` | `StatusInternalServerError` | could not cancel the Wi-Fi package upgrade | user cannot act | none | no |
| `wifi_roaming_excluded.go:53` | `StatusInternalServerError` | could not read the excluded networks | user cannot act | none | no |
| `wifi_roaming_excluded.go:69` | `StatusBadRequest` | choose a Wi-Fi network name | user can act | none | no |
| `wifi_roaming_excluded.go:76` | `StatusInternalServerError` | could not save the choice | user cannot act | none | no |
| `wifi_roaming_excluded.go:93` | `StatusInternalServerError` | could not save the choice | user cannot act | none | no |
| `wifi_score.go:183` | `StatusBadRequest` | days must be between 1 and 90 | user cannot act | none | no |
| `wifi_score.go:196` | `StatusInternalServerError` | could not read the signal history | user cannot act | none | no |
| `wifi_score.go:208` | `StatusInternalServerError` | could not read the signal history | user cannot act | none | no |
| `wifi_score.go:219` | `StatusInternalServerError` | could not read the signal history | user cannot act | none | no |
| `wifi_score.go:227` | `StatusInternalServerError` | could not read the roaming history | user cannot act | none | no |
| `wifi_score.go:235` | `StatusInternalServerError` | could not read the roaming history | user cannot act | none | no |
| `wifi_score.go:242` | `StatusInternalServerError` | could not read the roaming history | user cannot act | none | no |
| `wifi_secret.go:149` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `wifi_secret.go:154` | `StatusBadRequest` | invalid passphrase request | user cannot act | none | no |
| `wifi_secret.go:158` | `StatusBadRequest` | invalid section | user cannot act | none | no |
| `wifi_secret.go:165` | `status` | `msg` | user cannot act | none | no |
| `wifi_secret.go:170` | `StatusBadRequest` | `reason` | user cannot act | none | no |
| `wifi_secret.go:178` | `StatusInternalServerError` | could not generate a passphrase | user cannot act | none | no |
| `wifi_secret.go:182` | `StatusBadRequest` | the passphrase must be 8 to 63 printable characters | user cannot act | none | no |
| `wifi_secret.go:192` | `StatusBadRequest` | the new passphrase is the same as the current one | user cannot act | none | no |
| `wifi_secret.go:203` | `StatusInternalServerError` | could not prepare the change | user cannot act | none | no |
| `wifi_secret.go:210` | `StatusInternalServerError` | could not prepare the change | user cannot act | none | no |
| `wifi_secret.go:217` | `StatusInternalServerError` | could not prepare the change | user cannot act | none | no |
| `wifi_secret.go:237` | `StatusInternalServerError` | could not prepare the change | user cannot act | none | no |
| `wifi_secret.go:257` | `StatusBadRequest` | invalid passphrase change | user cannot act | none | no |
| `wifi_secret.go:262` | `StatusBadRequest` | tick the confirmation: the network's clients will disconnect | user cannot act | none | no |
| `wifi_secret.go:269` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `wifi_secret.go:276` | `StatusNotFound` | device not found | user cannot act | none | no |
| `wifi_secret.go:283` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `wifi_secret.go:289` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `wifi_secret.go:294` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `wifi_secret.go:298` | `StatusConflict` | `busy` | user cannot act | none | no |
| `wifi_secret.go:306` | `StatusNotFound` | passphrase change not found or expired; preview again | user cannot act | none | no |
| `wifi_secret.go:308` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `wifi_secret.go:313` | `StatusConflict` | another passphrase change is in progress on this device | user cannot act | none | no |
| `wifi_secret.go:318` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `wifi_secret.go:322` | `StatusInternalServerError` | could not start the change | user cannot act | none | no |
| `wifi_secret.go:335` | `StatusBadRequest` | invalid device ID | user cannot act | none | no |
| `wifi_secret.go:341` | `StatusInternalServerError` | could not load passphrase changes | user cannot act | none | no |
| `wifi_secret.go:349` | `StatusInternalServerError` | could not load passphrase changes | user cannot act | none | no |
| `auto_channel_run.go:724` | `StatusInternalServerError` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `best_practice.go:233` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `best_practice_fix.go:93` | `StatusServiceUnavailable` | settings changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `chat_destinations.go:170` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `chat_find.go:218` | `StatusInternalServerError` | the stored chat destination could not be decrypted; verify the configured encryption key | user cannot act | none | yes: encryption key / SSH disabled |
| `config_change_batch.go:283` | `StatusServiceUnavailable` | settings changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `config_changes.go:253` | `StatusBadGateway` | could not open a verified SSH session to the device | user cannot act | SSH | yes: ssh / rpcd |
| `config_snapshots.go:244` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `config_snapshots.go:266` | `StatusInternalServerError` | stored snapshot could not be decrypted; verify the configured encryption key | user cannot act | snapshot | yes: encryption key / SSH disabled |
| `device_backups.go:350` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `device_backups.go:369` | `StatusInternalServerError` | stored backup could not be decrypted; verify the configured encryption key | user cannot act | none | yes: encryption key / SSH disabled |
| `device_health.go:64` | `StatusServiceUnavailable` | SSH operations are disabled: server encryption key is not configured | user cannot act | SSH | yes: encryption key / SSH disabled |
| `device_health.go:67` | `StatusInternalServerError` | stored SSH credential could not be decrypted; verify the configured encryption key and restore | user cannot act | SSH | yes: encryption key / SSH disabled |
| `device_health.go:70` | `StatusInternalServerError` | stored SSH credential is not a supported private key | user cannot act | SSH | yes: stored SSH credential |
| `device_health.go:81` | `StatusBadGateway` | could not connect to the enrolled device over SSH | user cannot act | SSH | yes: ssh / rpcd |
| `device_health.go:86` | `StatusBadGateway` | SSH connection or pinned host-key verification failed | user cannot act | SSH | yes: ssh / rpcd |
| `device_restore.go:219` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `device_restore.go:262` | `StatusInternalServerError` | stored backup could not be decrypted; verify the configured encryption key | user cannot act | none | yes: encryption key / SSH disabled |
| `device_restore.go:279` | `StatusBadGateway` | could not open a verified SSH session to the device | user cannot act | SSH | yes: ssh / rpcd |
| `devicestate_refresh.go:160` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `dhcp_check.go:387` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `dhcp_reservation_changes.go:222` | `StatusServiceUnavailable` | reservation changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `dhcp_reservation_changes.go:248` | `StatusBadGateway` | could not open a verified SSH session to the device | user cannot act | SSH | yes: ssh / rpcd |
| `dhcp_reservation_changes.go:393` | `StatusServiceUnavailable` | reservation history is unavailable: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `dhcp_reservation_changes.go:440` | `StatusServiceUnavailable` | reservation changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `firmware_rollout_controller.go:333` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `firmware_upgrade.go:763` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `guest_bot.go:786` | `StatusInternalServerError` | could not read the bot chats; verify the configured encryption key | user cannot act | none | yes: encryption key / SSH disabled |
| `guest_bot.go:878` | `StatusInternalServerError` | could not read the bot chats; verify the configured encryption key | user cannot act | none | yes: encryption key / SSH disabled |
| `home_assistant.go:447` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `ipam_auto_api.go:143` | `StatusServiceUnavailable` | the automatic rule needs the server encryption key to be configured | user cannot act | none | yes: encryption key / SSH disabled |
| `ipam_auto_api.go:293` | `StatusServiceUnavailable` | reservation changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `ipam_plan_api.go:68` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `ipam_plan_api.go:285` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `ipam_plan_auto_api.go:124` | `StatusServiceUnavailable` | automatic reservations need the server encryption key to be configured | user cannot act | none | yes: encryption key / SSH disabled |
| `ipam_stale_auto.go:382` | `StatusServiceUnavailable` | the automatic rule needs the server encryption key to be configured | user cannot act | none | yes: encryption key / SSH disabled |
| `maintenance_ops.go:108` | `StatusBadGateway` | could not read the device services over SSH | user cannot act | SSH | yes: ssh / rpcd |
| `nrsyncd_status.go:46` | `StatusBadGateway` | could not open a verified SSH session to the device | user cannot act | SSH | yes: ssh / rpcd |
| `reservation_undo.go:96` | `StatusServiceUnavailable` | reservation changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `roaming_profile_runs.go:245` | `StatusServiceUnavailable` | settings changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `roaming_profile_runs.go:581` | `StatusServiceUnavailable` | settings changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `settings_view.go:97` | `StatusServiceUnavailable` | SSH operations are disabled: server encryption key is not configured | user cannot act | SSH | yes: encryption key / SSH disabled |
| `shared_settings_runs.go:204` | `StatusServiceUnavailable` | settings changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `shared_settings_runs.go:483` | `StatusServiceUnavailable` | settings changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `shared_wifi.go:207` | `StatusServiceUnavailable` | shared Wi-Fi is disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `shared_wifi.go:751` | `StatusServiceUnavailable` | shared Wi-Fi is disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `vlan_ssid.go:222` | `StatusServiceUnavailable` | Wi-Fi passphrases are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `vlan_ssid.go:371` | `StatusServiceUnavailable` | Wi-Fi passphrases are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `wifi_consistency.go:328` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `wifi_consistency.go:375` | `StatusServiceUnavailable` | server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `wifi_optimize.go:284` | `StatusServiceUnavailable` | settings changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |
| `wifi_package_upgrade_api.go:98` | `StatusBadGateway` | could not open a verified SSH session to the device | user cannot act | SSH | yes: ssh / rpcd |
| `wifi_secret.go:197` | `StatusServiceUnavailable` | passphrase changes are disabled: server encryption key is not configured | user cannot act | none | yes: encryption key / SSH disabled |

## Ten most frequent uncovered jargon words

| Word | Uncovered calls | One plain sentence to use instead |
|---|---|---|
| rollout | 103 | OpenManage could not continue updating several devices at once. Nothing was changed; try again. |
| radius | 20 | OpenManage could not use its Wi-Fi sign-in feature. Ask whoever runs OpenManage to check it. |
| inventory | 14 | OpenManage could not read what this device runs. Try again. |
| snapshot | 13 | OpenManage could not read the saved settings. Try again. |
| dhcp | 9 | OpenManage could not read or change the addresses this router hands out. Try again. |
| ssid | 8 | OpenManage could not use that Wi-Fi name. Check it and try again. |
| vlan | 7 | OpenManage could not read or change the network separation settings. Try again. |
| json | 5 | The browser sent something OpenManage did not understand. Reload the page and try again. |
| http | 2 | OpenManage could not reach that address. Check it and try again. |
| digest | 2 | OpenManage could not check the file. Try again. |

Counts are calls containing the word that no `plainError` rule covers today. The rewrite should start with these ten, then the rest of the `no` rows above.
