---
title: Heatmaps
description: See where people click on each page and how far they read, with nothing that says who.
icon: flame
order: 22
---

# Heatmaps

Heatmaps show where people click on each page and how far down they read. Clicks are kept with no name, id or address, so they work for every visitor, including those who haven't agreed to tracking.

## Turn them on

Heatmaps are on for new projects. If they are off, an admin presses **Turn on heatmaps** on the Heatmaps page. Nothing else to install: the script you already have sends them.

## What is recorded

For each page view, the script sends:

- **Clicks:** where on the page, and a short selector for the button or link that was clicked. Across the page width the spot is kept as a share, so it lines up on any screen.
- **How far they read:** the deepest point the visitor scrolled to.
- **Attention:** how many seconds each part of the page was on screen (script 0.4.1 or later).
- **The page's layout as boxes:** where headings, text, buttons, links, images and fields sit, and their size. Never a word or a picture. Sent once per page and layout.

The visible words on a button are never sent, since they can hold a person's name or pay details. To give an element a name in the heatmap, use `data-heat-label` (or its `aria-label`):

```html
<button data-heat-label="Buy now">...</button>
```

Nothing inside a form field, or inside anything marked `data-replay-mask` or `data-replay-block`, gets a name. A click inside a scrolling box is also kept relative to that box, and a click inside an open dialog is filed under that dialog.

Clicks are grouped by screen size: **Mobile** (narrower than 768 px), **Tablet** (768 to 1279 px) and **Desktop** (1280 px and wider). In a single-page app, each route gets its own heatmap.

## Read a heatmap

Pick a **Page**, a screen size, and a **Range** (7, 30 or 90 days). If clicks happened inside a dialog, a **Layer** menu shows it on its own.

Four numbers sit at the top:

- **Clicks** from page views.
- **Per visit:** clicks in an average view.
- **Top elements:** the share of clicks that land on the five most clicked elements.
- **Read to the end:** the share of views that reached the bottom, and how many read half.

Then four views:

| View | What it shows |
|---|---|
| Clicks | Heat over the page, from deep blue (cool) to red (hot). Hover to inspect a spot, click to pin it. |
| Elements | The most clicked buttons and links outlined on the page, ranked. |
| Scroll | Bands down the page with the share of views that read that far, and lines at 75, 50 and 25 percent. |
| Attention | How long people looked at each part, from glanced to read. |

Below, **When people click** shows every click on the page by day and hour, in your project's time zone.

## What the page is drawn on

When session replay has a recording of the page, the heatmap is drawn on it, masked the same way recordings are. Without one, it's drawn on the page's layout as boxes, or on a plain grid until those arrive. See [Session replay](/replay).
