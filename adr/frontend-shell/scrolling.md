---
status: accepted
date: 2026-09-15
---

# The document is the only thing that scrolls a page

The application shell used to be exactly as tall as the viewport, with the
page scrolling inside its own `<main>`. On long pages the browser drew two
vertical scrollbars side by side. The shell's scroller was not the containing
block for absolutely positioned descendants, so anything using Tailwind's
`sr-only` (which is `position: absolute`) was laid out against the document
instead, at its static position deep inside the scrolled content, and
stretched the document to reach it.

We decided that the shell does not own scrolling. The document grows as tall
as the page and the browser's own scrollbar is the only vertical one. The
sidebar is `sticky` and one viewport tall, and scrolls its application tree
on its own; the top bar is `sticky` at the top of the content column.

## Considered options

- **Position the shell's scroller**: add `relative` to `<main>` so that it
  clips what it scrolls. A one-line change, verified to remove the symptom.
  Rejected because it keeps an arrangement in which a second scrollbar is
  possible at all, and relies on every future scroll container remembering
  the same rule.
- **An `sr-only` that stays in the flow**: override the utility so it is not
  absolutely positioned. Fixes the four places that use it today, but not
  the next absolutely positioned element that forgets a `relative` wrapper.

## Consequences

- An absolutely positioned element with no positioned ancestor is laid out
  against the document, which is now also what scrolls, so it cannot open a
  second scrollbar. Popovers still want a `relative` wrapper to be placed
  next to what opened them.
- A page does not get a definite height from the shell. A page that wants to
  reach the bottom of the viewport grows into it through `flex-1` from the
  shell down, not with `h-full` or `min-h-full`, which have nothing to resolve
  against. A page that needs a fixed height marks its root with
  `data-fill-viewport`: at desktop widths the shell is then exactly one
  viewport tall (`:has()`), and the page gets a definite height through
  `flex-1` and `min-h-0` without knowing how tall the chrome above it is. The
  deploy detail page does this; the pages that still size themselves
  with `calc(100vh-…)` subtract a guessed allowance instead.
- Nothing in a page scrolls vertically at full height, except in a page that
  fills the viewport, where the region it exists for (a log, an editor) does.
  A bounded region, such as a long list inside a panel, may scroll within a
  `max-h`.
- An overlay is not part of the page and may scroll on its own, but because
  the page behind it can now scroll, it locks the page while it is open with
  `useScrollLock`. The document keeps its scrollbar gutter while locked, so
  the page does not shift sideways where scrollbars take up space.
- An element that scrolls on its own inside the shell, such as the sidebar's
  application tree, contains its overscroll, so reaching its end does not
  carry on into the page.
- Below the shell's minimum width the document also scrolls horizontally, and
  the sidebar scrolls out of view with the content. Where a horizontal
  scrollbar takes up space, it covers the bottom few pixels of the sidebar.
  The shell is desktop-only by design.
