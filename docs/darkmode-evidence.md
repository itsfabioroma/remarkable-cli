# Display inversion evidence

This records the static rendering audit from the resumed REA session. It is
specific to the binaries below. The old standalone library provides names and
structural comparisons; its offsets and pixel-mode numbers must not be copied
into the current executable.

The follow-ups below are chronological. The final writing test supersedes the
earlier unresolved latency findings: after 13 captured strokes, the user
reported **“It feels normal now.”** No alternate waveform was used.

| Artifact | SHA-256 |
| --- | --- |
| `xochitl` | `9d6d844d793b6242345c7c25667451620c48b2cc28986a21049fa8d534042dd4` |
| `libqsgepaper.so` | `07aa9327f725288a5df5aebc33ea4b151c27d97d3b850279947ddddf3dd8ddec` |

The saved Ghidra/REA addresses have an artificial base of `0x100000`.
**Subtract `0x100000` to obtain an ELF virtual address.** This was checked
against the actual instructions with local `objdump`. At ELF `0x96a9f0` there
is unrelated regular-expression code; the saved REA procedure `0x96a9f0`
actually begins at ELF `0x86a9f0`. Runtime offsets additionally require the
executable's load bias.

## Buffer construction and ABI

REA evidence
`ev_1611b51d0d69b860cf5aa557155ef389e9665df8d7a31e14d347d06d22ae5bae`
decompiles the current framebuffer factory at REA `0x960c40` / ELF
`0x860c40`. Local disassembly at ELF `0x860ed4`–`0x860f94` confirms:

- The framebuffer object contains a 24-byte `QImage` at `+0x98`, a
  `QImage*` at `+0xb0`, and another 24-byte `QImage` at `+0xb8`.
- The first image wraps SWTCON's RGB plane. The format argument is `4` with
  stride `reported_stride * 4`, or `7` with stride `reported_stride * 2`.
- The RGB external-buffer constructor call is at ELF `0x860f1c`; its return
  address is **ELF `0x860f20`**.
- The second external-buffer constructor call is at ELF `0x860f40`; its
  return address is `0x860f44`. Its format argument is `24`, and its stride
  is the unscaled reported stride.
- Both constructor calls have null cleanup function and cleanup information.
- After temporary image copies are destroyed, the RGB image is assigned to
  object `+0x98`; `+0xb0` is set to the address of that image; the second image
  is assigned to `+0xb8`.

The constructor's imported symbol is
`_ZN6QImageC1EPhiixNS_6FormatEPFvPvES2_`.
At the AArch64 call site its arguments are:

| Register | Argument |
| --- | --- |
| `x0` | `QImage* this` |
| `x1` | External byte buffer |
| `w2`, `w3` | Width, height |
| `x4` | Signed 64-bit bytes per line |
| `w5` | Format enum |
| `x6`, `x7` | Cleanup callback, cleanup information |

The older library's named `EPFramebuffer::setBuffers` at REA `0x134540`
corroborates these member offsets and explicitly supports a custom `QImage*`
at `+0xb0`. Evidence:
`ev_c38c7c4ffd7423edcdaa92d89d30cf61781c959e2fd7e02857c54983d9263c7f`.
Its initializer is in
`ev_a4a6ced6720ad067af248ee3ba2daa125fc1c366d7aa345249dd27e01b297cce`,
and its constructor is in
`ev_0bcb94f8ea5f623f1f4ed457f2105048bdb1213208c5d2d2a39e95c6ae8936ed`.

## The second image is a change mask

Local disassembly of the current executable proves that `+0xb8` must not
be inverted as a color plane:

- At ELF `0x8251d8` and `0x825468`, callers obtain the framebuffer instance,
  pass its `+0xb8` image as argument `x4` to helper ELF `0x821000`, and pass a
  render image as `x2`. The render image falls back to the pointer at
  framebuffer `+0xb0` when no alternate image is configured.
- Helper `0x821000` compares 16-bit or 32-bit source pixels with a snapshot.
  Where unequal, it writes byte `0xff` into the corresponding second-image
  pixel. The 16-bit loop is at `0x8210f0`–`0x821104`; the 32-bit loop is at
  `0x8211b8`–`0x8211cc`.
- Helper ELF `0x825570` clips an affected rectangle to this second image,
  obtains writable scan lines, and clears the rectangle to zero. The clear
  loop is at `0x825618`–`0x82567c`.

These instructions establish mask semantics independently of the numeric
QImage format. They also support leaving rendering and snapshot comparisons
in the original color space while transforming only the controller's RGB
input.

## Dirty regions and update selection

The current swap implementation is REA `0x96a9f0` / ELF `0x86a9f0`.
Evidence:
`ev_fd281bcf3908522d3e94e4c56bf5a1182ccaa07a497e64d681beae414daeebf7`.
The saved full pseudocode is also copied in the original session's `impl.c`.
Its first instructions preserve:

| Register | Argument |
| --- | --- |
| `x0` | Framebuffer object |
| `x1` | `const QRegion*` |
| `x2` | Screen-mode map |
| `w3` | Update flags |

The analogous named implementation in the older library is evidence
`ev_f213294f41abff41c139c56a8368113749c3ab55c9b596f8535c08e88604abff`.
It splits incoming dirty regions among pen, animation, monochrome, content,
UI, and overlay modes. Full updates, sleep, animation coverage, temperature,
and pen flags select different controller requests. Current xochitl
additionally has presentation-mode-specific branches and different numeric
pixel modes.

The older wrapper clips regions to the image rectangle and can promote a
request to full-screen before calling the virtual swap implementation
(`ev_c38c7c4ffd7423edcdaa92d89d30cf61781c959e2fd7e02857c54983d9263c7f`).
The implementation can also enlarge animation regions to bounding rectangles.
Therefore, a transformation that updates only the initially supplied dirty
pixels would need to account for those enlargements.

## Synchronization and pixel ownership

The current executable's begin-update function is REA `0x9628d0` / ELF
`0x8628d0`. Local instructions show it:

1. Reads temperature under a separate mutex and selects temperature settings.
2. Loads the controller pointer from ELF data address `0x1850fb0`.
3. Acquires `controller + 0xa0` through `pthread_mutex_lock` at ELF
   `0x862980`, whose exact return address is **ELF `0x862984`**.

The mutex is left locked on successful return. Do not acquire that same
mutex around a whole swap call: swap calls this function internally.
There is no controller lock spanning the entire swap function.

The rectangle-update function is REA `0x9694b0` / ELF `0x8694b0`. Observed
REA evidence from the continuation:
`ev_e74932dd7782ac6f4d106a901a243bbf15a9395db898e5cd640819a977a17e04`.
This independent decompilation confirms the plane pointers and synchronous
conversion completion described below. Observed
instructions load two plane pointers from controller `+0x4110` and
`+0x4120`, allocate an update-owned converted image, and convert into it.
The small-region converter receives `+0x4120` as its RGB input (`x1`) and
`+0x4110` as its other plane (`x2`); actual RGB loads are visible in the
converter at ELF `0x876890`.
For larger regions, three conversion tasks are submitted and the function
waits for their queue and in-flight count to become empty
(`0x869998`–`0x8699ac`). Smaller regions invoke converter ELF `0x876640`
synchronously at `0x869bf4`.

End-update is REA `0x965780` / ELF `0x865780`. It copies update objects with
shared ownership into a pending batch, unlocks controller `+0xa0` at ELF
`0x865a98`, and notifies the display worker. The observed path supports
converted snapshots surviving asynchronously without retaining the raw
RGB input as the displayed pixel source.

## Supported design and limits

Static evidence supports intercepting the RGB constructor call, rendering into
a normal-color shadow image, and transforming the controller input before each
rectangle's classification/conversion. The controller mutex is already held.
The implementation covers the normalized rectangle plus all observed input
reads beyond its edges; see the latency investigation below. The change mask
is not modified.

The evidence does not constitute a live validation. Every pixel-mode branch
and every possible direct controller update path has not been exhaustively
audited. The caller-address guards, original ELF digest, actual dimensions,
stride, format, and successful mutex acquisition must be checked by the
implementation. Runtime pen latency, sleep/wake behavior, screen clearing,
and screenshot semantics still require device validation.

## Implementation

The implementation interposes the imported RGB QImage constructor and
`pthread_mutex_unlock`; it does not replace the swap vtable entry or rewrite
instructions. The constructor call and queue-update temperature unlock are
selected by exact return addresses. The native library verifies GNU build ID
`c2d96853e6e720be00f0fd71143d221439e7beba` and both original call instructions
before interpreting those offsets; the CLI checks the complete xochitl SHA-256.
It checks the dimensions, stride, pixel format, exact temperature mutex, and
controller RGB pointer.

Pixels reflect HSL lightness (`channel += 255 - max(R,G,B) - min(R,G,B)`),
so grayscale is inverted and hue/chroma are preserved. The change mask is
unchanged. The shadow buffer lives for the process lifetime.

All device installation files are under `/run`. A startup guard allows one
activation per explicit `on`; a later UI process restart uses the original
buffers. `off` removes the owned service override and restarts the original
process. Activation failure triggers the same recovery. No firmware or document
file is written.

## Device validation, 2026-10-20

- Device reports Paper Pro OS `3.29.0.153`; xochitl SHA-256 matches.
- Native RGB pixel tests pass with address and undefined-behavior sanitizers.
- CLI lifecycle tests and `go test ./...` pass.
- A separate full-screen RGB32 conversion benchmark on the tablet averaged
  18.32 ms across 30 iterations. This is transformation cost, not measured
  end-to-end pen latency.
- The library is inert when preloaded into an unrelated executable.
- First activation transformed a display update in process 2581, with the UI
  service active and zero automatic restarts. Actual image: 1620×2160,
  RGB32, stride 6528 bytes.

- Captured source and controller-input buffers were visually inspected. The
  source retains the stock light home screen; the controller input has a black
  background with readable white text/icons and preserved color hues.
- `darkmode off` restored a healthy stock UI (process 2945), removed the
  override/runtime data, and reported `enabled=false, active=false`.
- Re-enabling succeeded (process 3172). A normal UI refresh exercised the
  startup guard: process 3386 logged stock rendering and reported
  `enabled=true, active=false`, rejecting the old process's status.
- Re-enabling after that fallback succeeded (process 3631), with zero
  automatic service restarts. The device library SHA-256 matches the final
  embedded artifact:
  `18cd9f485275d6751f25139c7f32afab88db2655e515804ce798f3070c2d9797`.

In that initial implementation, `active` confirmed the current process ran the
transform and `batches` counted controller batches, not physical refreshes.
A whole-screen copy ran on each begin-update, including empty maintenance
batches. That implementation was replaced after the user reported writing
delay (below). The captured buffer is the controller input, not a photograph
of the e-ink panel.

## White notebook page investigation

The user reported a white page with a dark toolbar. A capture in process 3631
showed the notebook source already black (3,498,177 black pixels) and the
controller input white at those exact pixels. The notebook's `.content`
identified template `161fa864-3940-4df2-8dc7-a65b28b26f02:p`. The installed
template is the earlier experiment's **Dark Blank**, with a `#000000`
background fill. The `LastUsedTemplates` setting also selected that template.
This explains the captured inversion without a native rendering defect.

The direct white-clear hypothesis was investigated but not established for
this notebook. Converter REA evidence
`ev_79111160946ca9774f2b27b7f94e95d49dae803d2e4befdcdc25bad004dffa0d`
is retained at `/tmp/remarkable-darkmode-evidence/pixel-conversion.json`.
No constant-fill or pixel-mode patch was applied.

With the UI stopped, the current test notebook, **Notebook 4**, was changed
from Dark Blank to normal Blank (page template timestamp advanced from `1:1`
to `1:3`), and the last-used template selection was cleared. Original notebook
content/metadata and settings are backed up on the tablet under
`/home/root/remarkable-cli-backups/darkmode-template-20261020/`.
Handwriting files were untouched. The UI was restarted with the same native
library, process 4151, and its transform became active with zero automatic
restarts. This repair is specific to the leftover template selection; the
`darkmode` command itself does not modify notebooks or template defaults.

The user subsequently reported that dark mode appeared to be working.

## Writing latency investigation and bounded conversion

The user then reported delayed writing and requested keeping dark mode while
removing the delay. The original hook added a whole-screen conversion to every
begin-update, even empty batches. The revised hook transforms only the input
area needed by an actual queued rectangle.

The same queue-update REA evidence
`ev_e74932dd7782ac6f4d106a901a243bbf15a9395db898e5cd640819a977a17e04`
and current-binary disassembly establish:

- The call at ELF `0x8696a0`, instruction `0x97e4b4bc`, unlocks the temperature
  mutex at ELF data address `0x1861608`. Its return PC is `0x8696a4`.
- At that call, the original caller SP plus `0x168` contains four `int32_t`
  values: left, top, right, bottom (inclusive). These are already clipped and
  aligned to the controller's four-column/two-row requirements.
- The controller lock is still held. RGB reads, mode-17 classification, and
  conversion occur after this point. Both synchronous and three-worker paths
  finish reading input before queue-update returns.
- The classification pass at ELF `0x86f980` reads 16×16 tiles intersecting the
  rectangle, plus one source pixel immediately left of each tile.
- The SIMD converter reads groups of eight pixels beginning at the rectangle's
  left edge, which may only be aligned to four pixels. For example, an update
  from x=4 through x=15 reads through x=19.

The copy covers the union of these ranges:

```text
left   = max(0, (request.left & ~15) - 1)
top    = request.top & ~15
right  = max((request.right + 16) & ~15,
             request.left + ((request.right - request.left + 8) & ~7))
bottom = (request.bottom + 16) & ~15
```

Right/bottom are exclusive here and clipped to visible dimensions. Stride
padding remains unchanged, matching the initial implementation. Empty
maintenance batches do no transformation. The exported AArch64 unlock wrapper
captures original SP/LR before a compiler prologue and tail-calls a hidden C
helper; only the exact admitted caller can dereference its rectangle.

The RGB32 kernel additionally uses NEON byte vectors with scalar tails,
preserving the original lightness transform and alpha byte. Native tests cover
random colors, clipping, untouched pixels, padding, the left tile neighbor,
and the four-aligned/eight-wide read case. Tests pass with host ASan/UBSan and
as optimized AArch64 code on the tablet. `go test ./...` also passes.

Same-process tablet benchmark, actual 6528-byte stride:

| Work | Mean transformation time |
| --- | ---: |
| Original whole-screen kernel | 15.908 ms |
| Vectorized whole-screen kernel | 11.749 ms |
| 48×48 request, 3120 pixels with margins | 0.006 ms |
| 200×32 request, 7200 pixels with margins | 0.012 ms |

These are repeated-region conversion benchmarks, not end-to-end handwriting
latency. The revised library was installed with one UI restart and is active
in process 5732, with zero automatic restarts. Library SHA-256:
`d2133144173f702f54a4189b9fa6ef500f288d4b15bee12ce4e77b4d1c3312be`.
The first full-screen conversion measured 12.881 ms in the running hook.
The user reported **“Better, but still delayed”**, with the white line following
the pen continuously rather than appearing only on pen lift. The optimization
improved responsiveness but did not fully resolve the requested outcome.

Status now exposes `updates`, `pixels`, `conversionNanos`, and
`maxConversionNanos`. These are snapshots at activation/diagnostic capture,
not continuously updated counters. They measure transformation work, not
completed physical refreshes. Legacy status files remain readable.

### Remaining delay

A read-only probe of this loaded library's counters recorded 2294 rectangle
updates, 24,230,272 transformed pixels, and 123,565,625 ns of conversion work:
**0.0539 ms per update on average**, including larger startup/UI updates.
The maximum was 16.618 ms. These counters cover the conversion kernel, not
the entire interposer, firmware queue, or physical pen-to-display latency.
The probe read only the four known counter fields in `/proc/5732/mem`; their
addresses were recovered from a symbol-bearing build whose `.text` and
`.rodata` matched the installed artifact.

The pen-rendering path loads framebuffer `+0xb0` at ELF `0x82352c`, then obtains
QImage bits during renderer initialization at `0xd09f20`. A separate read-only
live identity check found:

- The active and embedded framebuffer QImages are both `0xaaaae7a86428`.
- Both QImage pixel pointers are `0xffff81a5d010`, exactly the hook's shadow.
- Controller RGB is `0xffff8a86d010`, exactly the hook's panel pointer.

The device's QtGui `QImage::constBits` disassembly established the field
layout used for that read. The live renderer's cached pointer was not sampled.
No detached active image or pen-to-controller bypass was established.

The inspected normal pen branch uses waveform 1, pixel mode 14, flags 2.
Inverting RGB does not itself select mode 17; mode selection precedes those
RGB reads. Pure black and pure white both avoid the converter's color flag.
No white-specific wait or supported faster-white switch was found through
enqueue. Waveform transition timing or physical panel response is a possible
cause of the residual lag, **not an established diagnosis**. No speculative
waveform patch was applied. Dark mode remains enabled with the bounded-copy
optimization, and eliminating the remaining visible delay is unresolved.

### Follow-up: full display path and guarded fast-pen trial

After the user reported that writing was still delayed, the unlock interposer
was changed to reject ordinary callers in a short AArch64 tail-call stub.
Previously even unrelated mutex unlocks entered the C helper's stack frame.
Diagnostic capture-file checks are now limited to once per 100 ms, and the
helper restores the real unlock's errno. These changes address overhead not
included in the pixel-conversion counters; they are not evidence that visible
writing delay is solved.

Optional diagnostics use a bounded, memory-mapped `/run` ring, enabled only by
`trace-enable` before startup. Events record update IDs, areas, modes and times,
not document contents or pen coordinates:

- Rectangle conversion before/after, and batch-lock release.
- The display worker's blocking DRM commit ioctl at return PC `0x87c8d0`.
- First-frame assignment via the exact `operator new(0xe8)` caller
  `0x8686fc`, whose `x26` contains the update descriptor. That site is enabled
  only after checking call instruction `0x97e4b3de`.

The frame-assignment event correlates an update ID with its actual first frame
and the matching commit's submission counter. A following arbitrary commit is
not sufficient to establish that association. The first frame after idle uses
`drmModeSetCrtc` at return PC `0x8646c8`, which is not currently traced.
Diagnostics cannot measure optical pen-to-ink latency.

Fresh current-binary evidence:

- Display worker: `ev_14e18a98bec8ddf99e107a5624381bb92d1aea4752dd5d3fe52dedbc7308a7e8`.
- Frame producer: `ev_a62f6f9c8ec637b0de2234d4c346aa7b32495c754685acc889d1debc69004dea`.
- Transition wrapper: `ev_93da15099a27508c22416fb5f1041c7a5b70c654d7e529f2cb9acc860a191972`.
- Actual pen worker: `ev_42aa888ebc896c51eac867cd1e2f3af54e2e4a8fa2cea1f3d2ff33131663b2e5`.

The producer already skips overlapping dependency waits between consecutive
ordinary pen updates (`c0=0,c1=1`); ghost-pen flag `c2` does not change that
rule. It can also insert a new update into already-generated frames after
checking scanline timing. Therefore a ring backlog alone does not establish
how long a pen update waits.

An idle/startup sample contained 907 events over 31.546 seconds of device
monotonic time. Blocking commit duration had median 11.754 ms, with median
commit-start cadence 11.767 ms. No pen contact occurred during the independent
evdev captures, so these figures must not be presented as writing latency.

Live waveform tables at approximately 24.5°C select the 22°C temperature
record. Normal pen waveform 1 maps black/white to physical states 0/30.
Its black-to-white drive has 19 frames of code 1, then 11 of code 2, then zero.
The reverse uses 30 nonzero frames as well. There is no leading zero-drive
delay, but the codes' voltage/optical meaning is not established. Ghost
waveform 5 uses exactly the same first 30 endpoint drive codes, followed by
additional zero frames; switching to it has no demonstrated speed benefit.

Stock animation waveform 7 has 11 frames and a dedicated charge-aware worker.
Its state mapping is different: `0→28` drives ten frames of code 1, whereas
`0→30` is entirely zero. The exact existing animation tuple is waveform 7,
pixel mode 7, flags 0. It must not be mixed with an assumed generic pen
palette.

An opt-in trial helper is prepared for that exact native path. Only an
original waveform 1 / pixel mode 14 / flags 2 / `c0=0,c1=1` request is eligible.
The helper changes its local descriptor to waveform 7 / mode 7 / `c1=0`.
The original request, image pixels, document and saved pen data are unchanged.
Flags are captured from the verified caller's `x22` before the helper's
prologue. A four-byte `/run/remarkable-cli-darkmode/pen-mode` control, if
explicitly created before startup, selects 0 (stock pen) or 1 (trial).
Ordinary installations do not create or enable it.
Change the existing inode with an aligned four-byte little-endian write;
never truncate or replace a control file while it is mapped by the UI.

The trial may change contrast or ghosting. A naturally occurring content
refresh after pen lift has not yet been observed. The framebuffer's 1500 ms
waveform-9 timer is thermal/history maintenance (normally gated at 28°C);
its separate waveform-8 idle maintenance is also history based. Neither is
an established image-quality refinement, and their native conditions were
not changed.

Host ASan/UBSan eligibility tests and optimized AArch64 eligibility tests on
the tablet pass. Native build, CLI build and `go test ./...` pass. The current
library is active in PID 10351 with zero automatic restarts, SHA-256
`926c7c11e58b2ea179152a3079fd3a5cdb68cd90738003b66fcbb2ef2a168341`.
At that stage the trial control remained **0**. A real writing sample was still required to
measure the remaining delay, test the alternative path and verify final page
quality.

### Accepted writing test

The subsequent triggered capture contained 13 strokes, 1,352 evdev SYN samples
and 1,339 queued updates during pen contact. All contact updates used the
stock waveform 1, pixel mode 3 and flags `[0,1,0,0]`. The median bounded
transform took 0.008375 ms; queue-to-first-frame emission had a median of
0.2115 ms and maximum of 1.21375 ms.

Ordered input-sample-to-queue association had median 2.048 ms, p95 4.46 ms
and maximum 28.82 ms. This is a temporal association, not proof of exact
input ownership or a measurement of optical latency. Frame commits had
median cadence 11.767 ms and blocking duration 11.755 ms. The native producer
can insert updates into ongoing scanout, so commits beginning before enqueue
do not imply negative latency or a complete-frame backlog.

After this capture, the user reported **“It feels normal now.”** The accepted
library was the PID 10351 build identified above. The unused waveform trial
implementation and control file were removed; the stock pen path remains in
use. Optional tracing is disabled during ordinary operation.

Local evidence is retained in `/tmp/remarkable-darkmode-evidence/`:
`trace-triggered.bin`, `pen-timing-triggered.csv`,
`trace-triggered-analysis.json`, and `accepted-profiling-build/`.

### On-device appearance control

The supported build constructs quick settings through the imported public
`QQmlComponent(QQmlEngine *, const QString &, QObject *)` constructor at ELF
return PC `0xd64668` (call instruction `0x97d0a083` at `0xd64664`).
The hook checks that caller and the exact resource path
`qrc:/qt/qml/xofm/modules/settings/qml/QuickSettingsWindow.qml`.
It reads the stock resource, verifies SHA-256
`90b9b395ce9ba58ab01d13cb2a0ace9f382ba660be2c8be52f4a46ce5f56e611`,
and inserts a small `ArkControls.FoldoutToggle` row into a temporary copy in
`/run/remarkable-cli-darkmode/`. Stock QML is not included in the repository.

An engine-owned `QAction` exposes the selected appearance to QML. Its signal
changes an atomic flag used by the existing bounded-copy helper, then queues
the public `clearGhosting()` slot to request a native full refresh. The receiver
is admitted only for the exact firmware, framebuffer singleton at ELF
`0x1861668`, vtable `0x1800ab0`, and an initialized shadow buffer. Failed
enqueue restores the previous mode. The light path copies original pixels,
and neither path changes notebook data.

The initial runtime menu fell back safely to stock with
`Non-existent attached object` at the added `Accessible.name` property.
That unsupported property was removed. Menu construction failures still
reconstruct the stock component.

The corrected combined library has SHA-256
`e25a7d2ec5e7d4174864733064074a25aac8e40e1f84fb86d0d6bdecb5b58df5`.
On the tablet, status recorded `dark:false` at update 64 and `dark:true` at
update 935, both in PID 13311 with zero automatic restarts. The journal had no
menu or invocation error. The user then confirmed **“Switch appears and both
modes work.”** Native ASan/UBSan checks, cross-compilation, `go test ./...`
and `go build -o remarkable .` passed.

The control is reached by tapping the battery indicator at the top right.
It changes appearance without restarting xochitl. CLI `darkmode off` still
uninstalls the temporary helper and removes the switch; reboot or a later
unguarded UI restart also returns to stock behavior.

### Requested test-library cleanup

After the user confirmed the switch, nine explicitly requested test documents
were moved to Trash: Dark notebook, Dark test notebook, Dark test PDF, Dark test
book, the generated Superhuman article `(dark)` copy, and Notebooks 2–5.
Only `parent` and `metadatamodified` were changed in their metadata; all unknown
JSON fields and document contents were preserved. The task-created Dark Blank
template's four exact UUID artifacts were archived outside the library.
Only the trashed Dark test notebook referenced that template; the saved
default was already Blank.

Original metadata and template artifacts are backed up on the tablet at
`/home/root/.local/share/remarkable-cli-backups/darkmode-cleanup-20261020T153523.441579000Z/`.
Local originals, staged metadata, the reviewed apply script and manifest are
in `/tmp/remarkable-darkmode-evidence/cleanup-20261020T153523.441579000Z/`.
The UI was stopped during the changes, then the owned temporary helper was
rearmed and started. PID 14234 reported `active:true`, `dark:true` and zero
automatic restarts after the library refresh.
The before/after library comparison was exactly 250 → 240 visible items:
the nine selected documents and one template disappeared, with all retained
item names and folders unchanged (`cleanup-verification.json`).
