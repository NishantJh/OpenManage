# Smart queue (SQM)

Keep calls and games smooth when the line is busy. The router shapes traffic so one large download cannot fill the queue.

## Where to find it

- **Home**: the offer card **Keep your internet smooth when it is busy.** It appears when your router is online and has an internet port. When smart queue is already on, the card shows **Open the tuner** instead of **Turn on**.
- The same offer card is on the router's **Overview** tab.
- **Device settings**: pick the router, then the **Smart queue (SQM)** section.

## How to use it

1. Press **Turn on** on the offer. It finds the device's internet port on its own, then runs a short speed test on the device itself against a public speed server, about 30 seconds. The result shows the measured download and upload in Mbit/s. The device picks the first upload method it has that works (curl, then its built-in fetch tool over HTTPS or plain HTTP, then openssl); if none works, upload shows as not measured. If the nearest server refuses the test, another one measures the download and the upload still goes to Cloudflare.
2. Read the package line. The offer installs `sqm-scripts` and `kmod-sched-cake` after you confirm.
3. Apply. The shaped rate is set to about 90% of the measured speed.
4. If the router already has a queue section on the wrong interface, the button says **Fix** and the card names the old and new interface. **Check again** reads the router now and reloads the card.
5. To tune it, use the tuner card. It suggests small rate changes from your speed tests and lag. **Check now** reads the device first and takes a fresh speed test on it (skipped while the line is busy or a night run is going), so the rates and speeds shown are live. Apply a suggestion yourself, or turn on **Auto**.
6. **Find best settings** (tuner card, any time): pauses smart queue, measures your real line speed, tries a few limits and shows the best with the lag each one gave. Nothing changes until you press **Apply these limits**. Takes about 10 minutes. The internet pauses for a few seconds, several times; Wi-Fi stays up. If anything fails your old limits come back.
7. **Night tune** (Auto mode only): tick **Re-tune smart queue every night**, keep **Start at: Quiet hours (automatic)** or pick an hour, and OpenManage runs the same test while the line is quiet and keeps the best limits. With quiet hours, OpenManage learns from your usage history when your line is least used (about 3 days of usage needed; until then it starts at 03:00). It skips a busy night or a metered line. In **Fine-tune**, **Busy limit** sets how much other traffic counts as busy (empty is automatic: 2 Mbit/s or 3% of your line speed, whichever is more; very low values can stop runs from ever starting). Under **Fine-tune**, **Plan speed down/up** is the speed your internet provider sells (optional): a test far below it, or from a far-away test server, never lowers your limits on its own; you get a suggestion instead. Before each night run OpenManage checks the device is not busy, tests three times and uses the middle result, and after changing the limits it tests again and puts the old ones back if the line got slower or laggier or the device CPU is overloaded. See **Past tests** for each result. The pause, each tried limit and the restore appear as one **Smart queue test** row in **Recent changes**, not as separate Off/On rows.
8. To undo a change, use **Undo** in the recent changes list.

## Safety and limits

- Router only. It needs a router with an internet (WAN) port. Access points do not run it.
- Top speed drops a little, about 10%, in exchange for steady latency.
- The internet pauses for a few seconds when SQM is applied or restarted. Wi-Fi stays connected.
- **Auto** is off by default. It keeps the rate between 50% and 95% of the best measured speed. It never runs while the device is busy or on a metered line.
- The speed test runs on the device, so a weak link on the OpenManage host cannot set wrong limits. It needs `uclient-fetch` with HTTPS (standard on OpenWrt). Without it the test falls back to the OpenManage host, says so, and Find best settings and night tune then need that host to be behind the router. A device with a very busy CPU refuses the test instead of reading low.
- A speed test taken while smart queue is on reads the capped rate. Those results are marked "capped by smart queue" and are never used to set limits; use **Find best settings**.
- Nothing is installed before the package line is shown and confirmed.
- Known issue: on some routers, the SQM fields can show "Not on this device" right after an apply. Check the result on the router's page.

Design notes: ../dev/design/one-button-setup.md

## Check your speed from Home

Admins see an **Internet speed** card on **Home** when a router is online. It shows the last test (download, upload, delay, when and which test server). Press **Test speed** to run a fresh test now, about 20 seconds. The test runs from the OpenManage server, so it reads the server's path to the Internet, not your phone's Wi-Fi. If the line is busy the card says so and waits; if smooth internet is on, the result reads its limit.

The busy limit and plan speeds are under **Fine-tune** in Night tune.
