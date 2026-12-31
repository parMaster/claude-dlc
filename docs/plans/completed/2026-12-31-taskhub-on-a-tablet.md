# taskhub: the list on a tablet

**Goal:** the user opens the list in the iPad's browser over the VPN, and takes a task from capture to done there, reviews included.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and the planning session's context is mostly research. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

The list works only inside agterm, so the user has to sit at the Mac to answer an agent. After this change a paired iPad shows the same list over OpenVPN, where the Mac has a fixed address. The sessions, the store and the server stay on the Mac.

Whoever can use the list can start agents and approve commands. So the VPN alone opens nothing: each device is paired once, and the user can remove it.

```
agterm row ── 127.0.0.1, new port each start ── secret of this start ──┐
                                                                       ├─▶ server ─▶ store
iPad ── VPN address, fixed port ── key of this device ─────────────────┘
          no key: an empty page and the field for a pairing code
```

## What the user sees

On the Mac, "Devices" at the top of the list opens this panel:

```
┌ Devices ──────────────────────────────────────────────────────┐
│ Tablet access   [On] [Off]    http://<VPN address>:<port>      │
│ Listening. / The VPN is not connected. / The port is in use.   │
│ [Pair a device]   Type this on the device: K7QM-4XRT   4:32    │
│ iPad   paired 3d ago, seen now                       [Remove]  │
└────────────────────────────────────────────────────────────────┘
```

On the iPad, the user opens the address, types the code once, and gets the list. Text fields have a button to send, and "Review" opens the review over the list.

## Decisions

**For the user to check**

- **Pairing uses a short code that the user types, not a QR code.** It is typed once per device. A QR code needs a new dependency or a few hundred lines of our own.
- **The page is plain http.** OpenVPN encrypts the way, but whoever runs the VPN server could read along. https was dropped, because the iPad would need a certificate installed by hand.
- **Sessions can't be opened on the iPad.** Question dialogs, plan approvals and prompts too long to show say "Answer this on the Mac".
- **The Mac must be awake, with the VPN up and the list's server running.** Otherwise the iPad says that the Mac doesn't answer. It can't start the server.
- **The iPad and the Mac each keep their own half-written text.** Sharing it was dropped, because one page could delete what is being written on the other.
- **Only an address of a VPN tunnel on this Mac is offered,** never one of the local network. The VPN has to be connected on the Mac itself; the one on the router is not enough. With it connected, the Mac had exactly one tunnel with an IPv4 address.

**Access**

- **Off by default, and switched on and off in the panel.** There is no new command. Off closes the address at once and keeps the paired devices.
- **The system picks a free port the first time, and the store keeps it,** so a bookmark survives restarts. If the port is taken later, the panel says so and nothing else is tried.
- **A second listener serves the VPN address; the one on 127.0.0.1 stays as it is.** The server looks at the Mac's addresses every few seconds. It listens only while the chosen one is on a tunnel, and it never listens on all addresses.
- **Each listener accepts only its own `Host` and `Origin`, and only its own kind of key.** The server's secret never leaves 127.0.0.1, and a device key doesn't work there.
- **A pairing code has 8 letters and digits, works once, and ends after 5 minutes or 5 wrong tries.** A new code replaces the old one. A pairing shows up in the panel at once, so a stranger is noticed.
- **A device gets a random key of 32 bytes. The store keeps only its SHA-256 hash.** A slow password hash is not needed for a random key. The browser keeps the key in `localStorage`; a cookie was dropped, because cookies are shared between all ports of an address.
- **Removing a device works from its next request.**
- **What a device may do is a list of allowed addresses,** not a list of forbidden ones. Not on it: stopping the server, opening a session, making codes, and managing devices.

**Reviews**

- **The hub shows the same review file in a frame over the list.** The file needs agterm for two calls only, submit and close. The hub puts a small stand-in for `agterm` into the page it sends, which hands both calls to the list around it.
- **The frame is sandboxed without the list's origin.** The document in it is untrusted, so it can neither read the device key nor call the server. The list accepts messages from that frame only, and only for that review.
- **A frame can't send a header, so its address holds a one-time code** that the list fetches with the device key. The server hands out only the file of a review that still waits.
- **Submit and cancel take the path of today's copy:** the server hands the answer to the original page, so `webrev.py` waits as before. Nothing is opened or selected in agterm.
- **Notes of an unfinished review are saved in the store as a draft,** because iPadOS may drop a page in the background. They are deleted with the review.

**Page**

- **It stays one page for both places.** The server tells it whether it runs on a device.
- **Touch gets visible buttons:** "Send" and "Save" beside each ⌘Enter hint, and "Start" without hovering. The page doesn't take the focus by itself there, because that opens the on-screen keyboard.
- **The page asks for changes at once when it wakes up.** After an update of taskhub it reloads itself, but only when no text is unsaved.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new dependency. All hub code is Go in `taskhub/`, and it reads no plugin files at run time.
- The list in agterm looks and works as before, except for "Devices". With access off, the server listens on 127.0.0.1 only.
- Text from tasks, agents and device names is shown as text, never as markup.
- Released migrations and old command names keep working. Everything works in manual permission mode.
- The repo is public: no addresses, device names or VPN details of the user, not even in tests, screenshots or the changelog. Tests use made-up addresses.
- Not included: a phone layout, notifications, https, other VPNs than one with a fixed address, showing a session on the iPad.
- If this grows too big, move reviews out, not pairing.

## Traps

**Server**

- `check` compares `Host` and `Origin` with the one address in `s.info`, and `/api/session` hands out `s.info.Secret` (`server.go`). Both must depend on the listener that took the request.
- `stop` shuts down one `http.Server`, and a replaced server must free the fixed port before the next one takes it. `ensureServer` starts the new one right after the stop, so a busy port needs a few tries.
- `serverInfo` in `server.json` is compared as a whole (`info != old`) and read by older binaries. Keep the VPN address out of it.
- `ownRow` and `rowPage` look for `127.0.0.1` rows. The iPad has no row, so nothing on its path may need one: `openReview` fails without it, and `checkReview` calls `showList` after a submitted copy.
- `pagePolicy` has `default-src 'none'`, which also blocks frames, and it forbids being framed. The list needs `frame-src 'self'`, and the review an own policy that allows its inline scripts.
- A frame made with `srcdoc` or a `blob:` address inherits the list's policy, so the review's scripts would not run. It needs an address of its own.
- `openTask` also gives a subagent's prompt back to its session (`releasePrompts`). Hiding "Open" on the iPad must not leave such a prompt without its Allow and Refuse buttons.

**Store**

- `addTask`, `addNote` and `addMessage` delete a draft by its name only. With a draft per device, each must delete only the sender's own. `closePrompt` must go on deleting the drafts of all devices, because the prompt is over for all.
- `draftName` allows `new`, `note`, `reply` and `prompt` only.
- The page reads the drafts from the store only once, in `start`.

**Page and review**

- Neither `tasks.html` nor `page.html` has a viewport line, so an iPad lays them out for a desktop width.
- `.go.start` is invisible without hover, and all text fields except the new task need ⌘Enter.
- Safari on iPad zooms into a field whose text is smaller than 16px. The list uses 15px and less.
- In a sandboxed frame without an origin, `localStorage` throws. `page.html` catches that and silently loses the notes, so the stand-in has to replace it before the page's own script runs.
- `page.html` calls `agterm.request('session.overlay.submit', {args: {value}})` and `agterm.request('session.overlay.close', {})`, and expects a promise. A failed submit must reject, so the notes stay.
- The colors come from `--agterm-*` variables that only agterm sets. The fallbacks exist, but nobody has looked at them in a light and a dark browser.

**Not tried yet**

- Whether the iPad reaches the Mac's tunnel address, both with its own VPN and at home through the router, which runs the VPN too. The VPN server may keep its clients apart. Try this before anything else.
- Whether macOS asks to allow incoming connections for a `go install` binary, and whether it asks again after each update.
- Whether a listener survives a dropped and returned tunnel. Closing and opening it again avoids the question.
- macOS may accept a packet for the VPN address that came in over the local network. Pairing must therefore hold without the VPN's help.
- Safari may delete a site's `localStorage` after 7 days without a visit, and a page on the home screen has a storage of its own. The user would pair again.

## Definition of Done

- [ ] On the iPad, a task goes from capture through a question, a permission prompt and a review to done, without touching the Mac. Proof: a live run with the user in the test build, in manual mode
- [x] A device without a key gets the empty page and nothing else, on every address of the server. Proof: a table test over all routes, for reads and writes
- [x] The server's secret fails on the VPN listener, a device key fails on 127.0.0.1, and a device can't call what isn't on its list. Proof: tests
- [x] A wrong `Host` or `Origin` is refused on both listeners, also the address of the other one. Proof: tests like `TestRequestsThatMustGetNothing`
- [x] A pairing code fails when used, expired, replaced or after 5 wrong tries. Proof: tests
- [x] A removed device gets nothing from its next request on. Proof: a test, and the live run
- [x] A paired device works after a restart of the server, at the same address. The store holds no usable key. Proof: tests
- [x] With access off, or with the address missing or not on a tunnel, only 127.0.0.1 listens. It listens again when the VPN returns. Proof: tests with made-up interfaces, and the VPN switched off and on live
- [x] A review sent from the iPad reaches `webrev.py` unchanged, with quotes, line breaks and `--notes` cards, and agterm's selection stays. Proof: tests with the fake `agtermctl`, and the live run
- [x] The review frame can't read the key or call the server, and a message from elsewhere does nothing. Proof: a test of the headers, and a hostile page tried in a browser
- [ ] Unfinished review notes survive a reload of the page. Proof: tried live on the iPad
- [x] Half-written text on the Mac and on the iPad don't touch each other. Proof: a test
- [x] A store from 0.7.0 moves up with its drafts, and its running agent can still report. Proof: a test on a version 5 store
- [x] The page wakes up from sleep, and all buttons and fields work with fingers and the on-screen keyboard. Proof: the user tries it on the iPad
- [ ] The list in agterm works as before. Proof: the existing tests pass, and the user looks at it

**What the live run left open.** On the iPad, a task went from Start through a question and a review to done. Pairing, removing and a dropped VPN worked too. The lines above without a tick lack only this:

- a permission prompt on the iPad: Claude never asked in two runs. Prompts are answered in tests, and one was allowed in a headless Firefox with made-up data
- review notes after a reload on the iPad; the headless Firefox kept them
- the user's own look at the list in agterm; the existing tests pass

## Work order

1. Try live what is marked "not tried yet", with the user and the iPad, on a throwaway page. Try the sandboxed frame in Safari too. If a point fails, stop and tell the user.
2. The migration, the second listener, pairing and its checks, with their tests.
3. The panel, and the page for touch. Everything but reviews can be used from here.
4. Reviews.
5. The live run with `make try`.

If the plan turns out too big, ship after step 3 and make reviews an iteration of their own.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, and `make test` in `taskhub/`
- [x] linter passes: `golangci-lint run ./...` in `taskhub/`, which `make test` runs too
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: switching access on, pairing, removing a device, what the iPad can't do, and who could read along
- [x] taskhub 0.8.0 and agterm 4.9.0 (for `page.html`), each with a `CHANGELOG.md` entry
- [x] iteration 5b is marked done in `docs/plans/wbs-task-hub.md`, and the progress log has a line
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.8.0` with the user's approval.
- Update the plugin, run `make install`, press the shortcut, switch access on and pair the iPad with the real list.
