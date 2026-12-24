---
worth: later
where: plugins/agterm/scripts/explorer.py:387
added: 2026-12-24
---
# the code explorer has not been checked in vanilla Ghostty

The explorer is written for agterm only. It exits with an error without `AGTERM_SESSION_ID`, and it opens its
page, notices the close and shows messages through `agtermctl`. The server and the page themselves don't need
agterm.

Unknown that settles this: whether Ghostty offers any way to show the page over a terminal, and if not, whether
opening it in a browser window is still useful enough. The browser route also needs another way to notice that
the page closed, since the server stops only when the overlay is gone.
