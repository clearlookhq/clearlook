# Design system

The product language for the open source product platform (PRD: "Open-source product platform (PostHog alternative)").
Name not decided yet; everything here is name-free.

**Direction.** Linear's discipline (one theme from three inputs, keyboard first, dense but never cramped),
dressed in our own materials: sage ink on quiet paper, grain on the chrome, dark floating docks,
colour that only ever means something. Product layout follows Visitors: a centred column, no sidebar,
a dark dock at the bottom as the main navigation.

References live in `docs/refs/`.

## Run it

```
npm install
npm run dev        # showcase at http://localhost:5173
npm run tokens     # rewrite src/styles/tokens.css from the default theme
npx tsx scripts/check-contrast.ts   # print key colours and contrast ratios
```

## Colour (`src/theme/generate.ts`)

Three inputs make the whole theme, light and dark: **base hue** (165, sage), **base tint** (0.022),
**accent hue** (150, green) and **contrast** (50). Everything is OKLCH, with chroma set as a share of the
sRGB maximum for that lightness and hue, so nothing clips and every hue reads equally vivid.

Every scale has 12 steps with fixed jobs:

| Step | Job | Step | Job |
| --- | --- | --- | --- |
| 1 | app background | 7 | border |
| 2 | subtle surface | 8 | strong border |
| 3 | hover | 9 | solid fill |
| 4 | pressed, selected | 10 | solid hover |
| 5 | selected hover | 11 | low contrast text |
| 6 | subtle border | 12 | high contrast text |

Fixed meaning: **green** booked, live, positive · **violet** commit, second series · **orange** best case,
forecast, warning · **blue** links · **red** errors. Only the accent follows the theme.

Text: `fg-1` to `fg-3` pass 4.5:1 on panel and surface in both modes. `fg-4` (about 3.5:1) is for icons,
placeholders and quiet counts only.

## Surfaces, back to front

`canvas` the desk · `chrome` app frame, grainy · `panel` white working sheet · `surface` grey inset card ·
`raised` pure white card inside a surface · `inverse` dark, grainy, floating (dock, popovers, tooltips).

Depth comes from hairline rings and soft layered shadows (`shadow-xs` to `shadow-lg`), never solid borders.
Radii nest: **outer = inner + gap** (the Objective card is 24 outside, 8 gap, 16 inside).

## Type

Figtree (variable) for everything, Geist Mono for ids and code. Weights 400 and 500 only.
Scale: 11, 12, 13, **14 base**, 15, 17, 20, 24, 32, 44. Numbers are always `tabular`.
Headings balance, paragraphs use `text-wrap: pretty`.

## Controls

Content 14 · container 16 · hit area 24 (40 on touch, via the `hit` utility). Unchecked is raised paper,
checked is solid ink (checkbox, radio). Glyphs fade, scale from 0.25 and unblur in.

**Switch** (AlignUI 2.0 shape, our colours): 38 × 24 squircle track, radius 6, 1px rim one shade darker than
the fill, hairline inner shade at the bottom. Knob is full height, 19 × 24, radius 6, white, six soft
layered shadows. On is accent. `size="sm"` is the same drawing at 26 × 16 for dense rows.

**Slider** (AlignUI 2.0 shape, our colours): 40 high, radius 8, label inside on the left, value on the right.
The fill is one step darker, never shorter than the label, and ends in an 8 × 24 white handle 4px inside its
end. Faint 3px step dots on the empty part. Pointer drags follow the fill; the native range input underneath
keeps keyboard and screen readers working.

## Buttons

Solids (`btn-solid` with `btn-accent`, `btn-danger`, `btn-ink`) are a soft top to bottom gradient of their
own hue, a 1px rim one shade darker, a lit top edge and a tinted drop. Paper (`btn-paper`) is near white
with a hairline rim and a bottom shade. Radius 7 / 9 / 11 for sm / md / lg, or a full pill. Use **one**
ink pill per view for the strong action, and make its label say exactly what happens.

## Motion

| Token | Use |
| --- | --- |
| `--dur-1` 120ms | hover, press, colour |
| `--dur-2` 180ms | toggles, icon swaps |
| `--dur-3` 240ms | menus, panels, switch knob |
| `--dur-4` 320ms | page level |

Ease out `cubic-bezier(0.2, 0, 0, 1)`. Springs have bounce 0. Press is always `scale(0.96)` (`press` utility).
Enter with opacity, a few px of lift and a short blur; exit faster with less of each. Never `transition: all`.
Everything respects `prefers-reduced-motion`. Things people use a hundred times a day do not animate.

## Components (`src/components`)

| File | What |
| --- | --- |
| `primitives.tsx` | Button, IconButton, Kbd, Count, Badge, LiveDot, Avatar, AvatarStack, Monogram, Spinner, Divider |
| `controls.tsx` | Checkbox, Radio, Switch, Input |
| `navigation.tsx` | TopTabs (gliding pill), Segmented, LineTabs, SidebarSection, SidebarItem (accent bar on the panel edge) |
| `surfaces.tsx` | AppFrame, Panel, InsetCard, RaisedCard, Card, Dock, InversePopover, Tooltip |
| `data.tsx` | Stat, Delta, Meter (stacked objective bar), Legend, BarList, AreaChart, Sparkline |
| `product.tsx` | BottomNav, PillSelect, RoundButton, TextTabs, InlineStat, FillRow, EventRow, Orb, SourceChip, ScoreRing, DotLegend, Term, DotGrid, CopyButton, Pulse, Globe |
| `command.tsx` | CommandMenu (⌘K), useHotkey |
| `chat.tsx` | Bubble, Reaction, MessageActions |
| `patterns.tsx` | StageRing, IconToggle, DateStepper, MetricStrip, ScheduleCard (week + agenda), PillTabs, Breadcrumbs, CurrentPlan, PlanCard, Dialog, AmountField, DashedChip, Composer, CodeBlock, Code, Toc, StackPicker |

## Copy

No em or en dashes in user-facing text. Sentence case. Say what happens ("Copy script tag", "Pause rollout").
