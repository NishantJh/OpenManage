The 14 UI Design Principles
Principle #1: Clarity
The interface should communicate clearly. Every element — label, icon, button, heading — should tell the user what it is and what it does without ambiguity.

Clarity means:

Button labels describe their action (“Save draft” not “Submit”)
Icons are universally recognized or paired with text labels
Form fields have visible labels (not just placeholder text that disappears)
Error messages explain what went wrong and how to fix it
If a user has to guess what something does, clarity has failed. When in doubt, use plain language and test with real users.

Principle #2: Consistency
Consistent interfaces are predictable interfaces. When buttons, colors, typography, spacing, and interactions follow the same patterns throughout a product, users build mental models that let them navigate without thinking.

Consistency operates on three levels:

Internal consistency — elements behave the same way within your product
External consistency — your product follows conventions users know from other apps
Design system consistency — a shared component library ensures every team member uses the same building blocks
This is where design systems and component libraries become essential. When every designer and developer works from the same source of truth, consistency is built into the process — not layered on afterward.

Principle #3: Visual Hierarchy
Visual hierarchy controls what users see first, second, and third. It uses size, color, contrast, spacing, and position to establish the relative importance of elements on a page.

A strong hierarchy means users can scan a page and immediately understand its structure — the primary action stands out, supporting content is accessible but not distracting, and the eye flows naturally through the layout.

Key techniques: make primary CTAs larger and more colorful, use consistent heading sizes (H1 > H2 > H3), and give the most important content the most visual weight.

Principle #4: Feedback
Every user action should produce a visible response. Feedback confirms that the system received the user’s input and communicates the outcome.

Button clicks → visual state change (pressed, loading, complete)
Form submission → success message or error details
Drag and drop → visual indicators showing valid drop zones
System processing → progress indicators or skeleton screens
Without feedback, users are left wondering “Did that work?” — leading to repeated clicks, frustration, and errors. Even small feedback (a button color change, a subtle animation) makes a significant difference.

Principle #5: Accessibility
An accessible interface works for everyone — including users with visual, motor, auditory, or cognitive disabilities. Accessibility isn’t an afterthought; it’s a fundamental design requirement.

Essential accessibility practices:

Meet WCAG color contrast ratios (4.5:1 for normal text, 3:1 for large text)
Ensure all interactive elements are keyboard-navigable
Provide alt text for images and ARIA labels for custom components
Don’t rely on color alone to convey information
Support screen readers with semantic HTML structure
Designing with real UI components — as opposed to static mockups — makes accessibility easier to validate early. When your prototype uses the same HTML and ARIA attributes as the production code, accessibility issues surface during design rather than after launch.

Principle #6: Simplicity
Simplicity means removing everything that doesn’t serve the user’s goal. Every extra element, option, or decoration adds cognitive load. The best interfaces feel effortless because they’ve been ruthlessly edited.

Simplicity doesn’t mean minimalism for its own sake. A complex dashboard with 50 data points can still feel simple if the information is well-organized and the user can find what they need quickly. The measure of simplicity is task completion — can the user accomplish their goal without confusion or unnecessary steps?

Principle #7: Flexibility
A flexible interface accommodates users with different skill levels, preferences, and contexts. It provides multiple paths to the same outcome.

Examples of flexibility:

Keyboard shortcuts for power users alongside point-and-click for beginners
Search and browse navigation for content discovery
Customizable dashboards that let users prioritize what matters to them
Responsive layouts that adapt to screen sizes and input methods
Principle #8: Error Prevention
The best error handling is preventing errors in the first place. Design interfaces that make it difficult for users to make mistakes.

Use inline validation to catch form errors before submission
Disable buttons when required fields are empty
Show confirmation dialogs for destructive actions (“Delete this item?”)
Use sensible defaults so users start from a reasonable state
Constrain inputs — date pickers instead of free text, dropdowns instead of open fields
When errors do occur, messages should be specific, human-readable, and actionable: “Email address must include an @ symbol” is far better than “Invalid input.”

Principle #9: Affordance
Affordance means an element’s appearance suggests how to interact with it. Buttons should look clickable. Links should look different from regular text. Drag handles should look grabbable.

Good affordance reduces the need for instructions. Users should be able to look at a component and understand what it does. When affordances are ambiguous (Is that a button or a label? Is that text editable?), users hesitate — and hesitation means friction.

Principle #10: User Control
Users should feel in control of the interface, not controlled by it. This means:

Providing undo/redo for significant actions
Letting users cancel operations in progress
Avoiding unexpected changes to the page (no auto-redirects, no surprise modals)
Giving users control over notification frequency and preferences
An interface that forces users down a single path — or makes irreversible changes without warning — creates anxiety. Control creates confidence.

Principle #11: Efficiency
Efficient interfaces minimize the steps, clicks, and cognitive effort required to complete a task. This is especially important for frequently used features and high-volume workflows.

Efficiency techniques:

Remember user preferences and recent selections
Provide keyboard shortcuts for common actions
Use progressive disclosure to show advanced options only when needed
Reduce form fields to the absolute minimum required
Principle #12: Familiarity
Leverage conventions users already know. A shopping cart icon, a hamburger menu, a magnifying glass for search — these patterns are deeply ingrained. Using established conventions means users spend zero cognitive effort learning your navigation.

Familiarity extends to layout patterns too. Users expect primary navigation at the top or left, content in the center, and actions at logical endpoints. Novelty is welcome in branding and visual design; in navigation and interaction patterns, predictability wins.

Principle #13: Closure — Sequences Should Have Clear Endpoints
Every user journey should have a clear beginning, middle, and end. When a user completes a task (submitting a form, making a purchase, finishing onboarding), the interface should confirm completion and suggest the next step.

Without closure, users feel uncertain: “Did my order go through?” “Is my account set up?” Success states, confirmation screens, and completion summaries provide the psychological closure users need to move forward confidently.

Principle #14: Progressive Disclosure
Show users only what they need at each step. Advanced options, detailed settings, and edge-case features can be hidden behind expandable sections, “Advanced” links, or secondary screens.

Progressive disclosure keeps the interface simple for most users while still providing power and flexibility for those who need it. It’s a practical application of the simplicity principle — you’re not removing features, you’re organizing them by frequency of use.

---

# Development rules for large, complex UI

Engineering rules that apply to every UI change. Full how-to and per-slice checks: [docs/reviews/ui-review-2026-11-13.md](docs/reviews/ui-review-2026-11-13.md) (section S0).

0. **Same job, same component.** One job has one kit component and one look on every page: dropdown `Select`, text `TextInput`, search `SearchInput`, on/off setting `Toggle`, list/ack tick `Checkbox`, 2-5 options `Segmented`, filters with counts `Chips`, row actions `Menu`, status `StatusPill`, buttons `Button`, lists `DataTable`, messages `Callout`, confirms `ConfirmDialog`. No raw `select`, `input`, checkbox or `details` menu in pages. If the kit lacks the control, add it to `components/ui` first. Pages never restyle kit controls. Inventory and migration: S15 in the review file.
1. **Design system.** No hex colours, rgba, pixel font sizes below 11 px or z-index numbers in new code. Use theme tokens. Reuse `components/ui` before writing markup. Use an 8 pt spacing scale. Build mobile first with `rem`, `%`, `dvh`. Use container queries for reusable widgets.
2. **Structure.** Keep components under 150-200 lines (and under 12 KB). Separate presentational components (props in, callbacks out) from containers and hooks that call the API. Type all props explicitly: no `any`, no spreading unvalidated `...rest` onto DOM elements. Do not add new dependencies without approval.
3. **State.** Model multi-step flows as a union (`idle | loading | success | error`), not overlapping booleans. Keep server data out of global stores. Put shareable UI state (tab, filter, range, search) in the URL.
4. **Four states on every data view.** Loading uses a layout-matched skeleton. Empty shows a message and one primary action. Error shows a readable message with Retry, inside an error boundary per widget. Populated handles long text (ellipsis), missing avatars, and long lists (paginate or virtualise over 100 rows). Every mutation shows busy feedback. Destructive actions use an in-app confirm, never `window.confirm`.
5. **Accessibility.** No click handlers on `div` or `span`; use `button`, `a`, `input` or `dialog`. Meet WCAG AA: 4.5:1 text, 3:1 large text and interactive borders. Every interactive element has a visible `:focus-visible`. Modals trap focus and restore it. Icon-only buttons have `aria-label`. Status is never shown by colour alone.
6. **Workflow.** Outline the component tree, state and edge cases before coding a new view. Before a PR: type-check, build, no unused imports, no `console.log`, no leftover `TODO`. State the manual checks in the PR body if there is no test runner.

---

# Element checklist (applies to every element, on every page)

Every button, link, field, dropdown, toggle, tab, chip, card, table, pill, menu, dialog, chart, tile and message must pass all of these before a PR merges. Reviewers check the elements the PR adds or touches.

1. **Component:** it is the kit component for its job (rule 0). No raw control, no page-level restyle.
2. **Tokens:** colours, sizes, radius and spacing come from tokens. No literals.
3. **Label (P1):** visible, plain-word label or text; buttons name their action; icons have text or `aria-label`.
4. **Same as elsewhere (P2):** same look, wording and behaviour as the same element on other pages (same status words, same date format, same confirm).
5. **Hierarchy (P3):** at most one primary action per card or page area; destructive actions are not next to everyday ones at the same weight.
6. **Feedback (P4):** shows hover, focus, pressed, busy, success and error states.
7. **Accessible (P5):** keyboard reachable, visible focus ring, 4.5:1 text and 3:1 borders, not colour-only, 44 px tap target on phones.
8. **Necessary (P6, P14):** it serves the page's goal; advanced options sit behind a disclosure; no duplicate of something already on the page.
9. **Responsive (P7):** works at 390 px and 1440 px without sideways page scroll.
10. **Safe (P8, P10):** constrained input where choices are known, sensible default, inline validation, in-app confirm for destructive actions, undo or cancel where possible.
11. **Looks like what it does (P9, P12):** clickable things look clickable; read-only text does not look like a field; familiar icons.
12. **Fast (P11):** remembers last choices where useful; no extra steps.
13. **Ends clearly (P13):** a finished action says it is done and what is next.
14. **Four states:** loading, empty (with next step), error (with Retry) and populated (long text, many rows) are handled.

A PR that touches web/ includes this checklist in its body with each item ticked or an exception noted.
