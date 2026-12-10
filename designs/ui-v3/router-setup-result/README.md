# Router setup result step (mockup | build)

Mockup: `docs/mockups/ui-v3/html/ob3-router.html` (`?view=result-wandown`, `?view=result-stepfail`). Build: lab app on 25.12 routers, result step after a failed run.
Files: `compare-<step|wan>-<simple|expert>-<light|dark>-<1440|390>.png`. `step` = a step other than the internet step failed. `wan` = the internet step failed.

## Differs from mockup
- `wan`: the mockup shows the "Internet not up yet" state (settings applied, no internet). The build shows the "Setup did not finish" state (internet step failed to apply), so the callout title and text differ by design. Buttons and layout match.
- `wan`: the build's Internet check rows read "could not use the saved login" in the lab because the lab router has no route for the check. The mockup shows a mid-check state.
- Simple and Expert look the same in both.
