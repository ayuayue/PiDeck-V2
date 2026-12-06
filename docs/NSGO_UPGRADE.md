# NSGo upgrade

## 2026-12-06 v0.5.0 upgrade

PiDeck pins `github.com/nsgo-dev/nsgo` and its `go tool nsgo` command to the stable `v0.5.0` release. The Go directive moves from `1.27.3` to `1.27.4`, matching the release's minimum toolchain. Existing formula and diagram plugin revisions remain pinned; both compile with the upgraded core.

The application migration covers three breaking APIs:

* Command palettes and quick-open use `ui.Command.EmptyText`; `Empty` now accepts a custom node.
* Reply shortcut rule editors use `base.Collapsible.Content` instead of the removed `base.CollapsiblePanel`.
* Model settings replace `base.Select` Parts with the release's trigger, popup, search field, item renderer and clear-button fields, and use `OnChange func(*string)`. Provider/model identities, search, keyboard selection, clear behavior and persisted values remain covered. Pointer selection still commits on release to prevent Windows click-through into the field beneath the popup.

Focused validation covers workbench model settings, palettes, quick-open and reply shortcuts, plus Markdown rendering in viewkit. Palette fixtures explicitly use their isolated pi session directory and wait for asynchronous startup before interaction. Windows native tests cover model linkage, keyboard selection, clearing and ordinary/double-font-scale layouts. One combined native run hit an intermittent `0xc0000005` in upstream Windows `paint.go` at `rtEndDraw`; the standalone double-scale case and the complete scale test subsequently passed. This remains a native rendering validation limitation, not an assertion failure or a confirmed fix. Generated screenshots remain under `internal/workbench/.nsgo/test/screenshots/windows/tools/` and are not committed.

The final headless selection passed 46 workbench tests and 21 viewkit Markdown tests; `internal/client` also compiled with no tests selected. This upgrade does not adopt optional new UI features or change application configuration formats. Full repository and cross-platform release builds were not run.

## 2026-12-04 nightly upgrade

PiDeck now pins NSGo to `v0.4.1-nightly.20261202.0.20261203163117-5547d53357c8` (`5547d53357c894191c2afd0cc219ab8ce5cc916d`). This is the current development nightly used by the application, not a stable `v0.4.1` release.

The upstream math and diagram renderers were extracted from the core module, so the matching `github.com/nsgo-dev/nsgo-formula` and `github.com/nsgo-dev/nsgo-diagram` revisions are pinned alongside NSGo. Markdown rendering now installs their `textview.Plugin` implementations; the mobile/Web build keeps formula rendering while retaining the existing diagram size decision. Locale catalog namespaces and generated catalogs were updated for the two extracted modules.

The layout migration replaces numeric `Style.FlexShrink` values with `core.NoShrink` and `core.Shrink(1)`, and updates the newer `SelectChange` and `CollapsiblePanel` APIs. The generated TSX runtime is now the upstream MoeJS runtime through the NSGo dependency graph.

PiDeck also uses three desktop capabilities from this nightly:

* Settings keybindings accept continuous sequences such as `ctrl+k ctrl+c`. Exact and prefix conflicts are rejected, Escape and timeout cancel a pending sequence, and reapplying settings removes obsolete sequence listeners. Existing one-stroke defaults remain unchanged.
* Local file rows expose absolute paths through native copy-only drag. Local file menus can put an absolute file on the system file clipboard; the result is reported asynchronously and remote/history rows are not exposed as local files.
* Close-to-tray only hides the main window while a visible tray exists. If the tray is unavailable, closing follows the normal quit/unsaved-file guard instead of hiding an unreachable window.

Other upstream capabilities were reviewed but not forced into PiDeck where there is no corresponding product behavior or signal to bind (for example multi-thumb sliders, reactive editor language functions, battery events, and camera/microphone controls). This keeps the upgrade focused and avoids adding configuration or platform behavior without an application owner.

Targeted validation covers Markdown/viewkit rendering, keybinding normalization/conflicts/router removal, native file clipboard and drag paths, tray close behavior, apptext catalogs, and the affected desktop packages. Full cross-platform release builds remain a CI/release concern.

## Previous upgrade

PiDeck V2 was upgraded from the pseudo-version:

```text
github.com/nsgo-dev/nsgo v0.0.0-20261115143443-330763d1c121
```

to the latest `main` revision available on 2026-11-18:

```text
github.com/nsgo-dev/nsgo v0.1.1-0.20261117160323-0d5b51b32e46
commit 0d5b51b32e467ca1ecd125e2a0adc20fcd3c1f25
```

The `nsgo` tool is pinned to the same module revision. The most recent stable tag at the time was `v0.1.0`; this app follows the repository and skill instruction to use the latest development version because the API is still changing quickly.

The upgrade spans 417 upstream commits. The direct application benefits are:

* Windows commits IME composition before input blur, fixing mixed Chinese/English editing when focus moves.
* Focused views removed from the tree now receive blur before the next focus, and completed `AfterFunc` timers are released promptly. This reduces stale input and lifecycle callbacks in long-running workbench sessions.
* `ui.Input` now merges caller styles, lets those styles override colors, and lets multiline inputs set height. Composer and settings controls inherit the intended layout.
* Layout and text measurement fixes preserve fractional measurements and improve mixed-size wrapped text.
* Desktop menu roles, notification lifecycle and WinSparkle localization improve native behavior.
* `nsgotest` now waits for pending engine commits, supports multiple packages and selected subtests, applies target build tags and enables reactive ownership checks. Tests expose invalid signal ownership instead of hiding it.
* `ui.IconButton.IconFunc` was removed; reactive icon access is now provided by `Icon func() *core.SVG`. PiDeck's session row was migrated to the new field.
* The platform secure-store API is available for future credential work. PiDeck still keeps its existing pi auth/models JSON contracts so installed users and pi itself remain compatible.

## Structure migration

The previous root package contained roughly 330 Go files and several monoliths: `app.go` was 4652 lines, `i18n.go` 3734, and the mobile, remote, settings, chat, Git and store files ranged from roughly 1200 to 2200 lines.

The code is now organized as:

```text
main.go, root_desktop.go, root_client.go
internal/
  architecture/
  client/
  workbench/
  remotewire/
  sessionimport/
  schedule/
  viewkit/
  apptext/
  appinfo/
  crashlog/
assets/
extensions/
webassets/
scripts/
```

Large workbench and client files were split by state, events, actions, settings sections, UI regions and protocol endpoints. Session readers became an independent `sessionimport` package. Translation data moved from Go maps to embedded JSON catalogs. Web embedding now lives under `webassets/site`, leaving committed Go sources beside generated site assets.

`internal/architecture/structure_test.go` enforces the dependency direction, desktop target exclusions and maximum source size. The rules and rationale are in [ARCHITECTURE.md](../ARCHITECTURE.md).

## Validation

The upgrade and migration are validated with:

```sh
go tool nsgo check
go tool nsgo test -- -short -count=1 -timeout 20m
go run ./scripts web
```

The Web build produces a Brotli wasm around 8.5 MB in this environment, below CI's 12 MB budget. The Web-enabled Windows host build is checked locally. Other release targets remain covered by the existing CI cross-build matrix.
