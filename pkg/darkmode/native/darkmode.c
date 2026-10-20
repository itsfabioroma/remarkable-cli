/*
 * Display-only dark mode for the exact Paper Pro xochitl 3.29.0.153 build.
 * Evidence and firmware identity: docs/darkmode-evidence.md.
 *
 * QImage renders into our process-owned shadow; the timing controller retains
 * its original buffer. Copy transformed RGB pixels for each queued rectangle,
 * including the converter's tile/halo reads, before its classification pass.
 * The existing controller lock is held across conversion.
 * The separate change mask and all document/pen data remain untouched.
 *
 * Imported QImage construction and mutex unlock symbols implement the transform.
 * The ioctl interposer additionally supports opt-in display timing diagnostics.
 * No executable, instruction, vtable, document, or persistent device
 * configuration is patched.
 */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <elf.h>
#include <errno.h>
#include <fcntl.h>
#include <link.h>
#include <pthread.h>
#include <stdbool.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>
#include "pixels.h"

#define STATE_DIR "/run/remarkable-cli-darkmode"
#define CTOR_PC 0x860f20u
#define UNLOCK_PC 0x8696a4u
#define BATCH_UNLOCK_PC 0x865a9cu
#define COMMIT_PC 0x87c8d0u
#define FRAME_ASSOCIATION_PC 0x8686fcu
#define QML_CTOR_PC 0xd64668u
#define TEMPERATURE_MUTEX 0x1861608u
#define CONTROLLER_POINTER 0x1850fb0u
#define FRAMEBUFFER_POINTER 0x1861668u
#define FRAMEBUFFER_VTABLE 0x1800ab0u
#include "trace.h"

static const uint8_t expected_build_id[] = {
    0xc2,0xd9,0x68,0x53,0xe6,0xe7,0x20,0xbe,0x00,0xf0,
    0xfd,0x71,0x14,0x3d,0x22,0x14,0x39,0xe7,0xbe,0xba
};
typedef void (*image_ctor)(void *, uint8_t *, int, int, long, int, void (*)(void *), void *);
typedef int (*mutex_unlock_fn)(pthread_mutex_t *);
typedef int (*ioctl_fn)(int, unsigned long, ...);
typedef void *(*operator_new_fn)(size_t);
typedef bool (*invoke_method_fn)(void *, const char *, int, int64_t,
                                const void *const *, const char *const *,
                                const void *const *);
static image_ctor real_ctor;
static mutex_unlock_fn real_unlock;
static ioctl_fn real_ioctl;
static operator_new_fn real_new __attribute__((used));
static invoke_method_fn invoke_method;
static uintptr_t app_base;
/* Assembly dispatch rejects ordinary calls before any C stack frame. */
static uintptr_t dark_unlock_site __attribute__((used));
static uintptr_t dark_batch_site __attribute__((used));
static uintptr_t dark_frame_site __attribute__((used));
static int admitted, width, height, format;
static size_t stride;
static uint8_t *panel, *shadow;
static _Atomic int shadow_ready;
static _Atomic int dark_enabled = 1;
static _Atomic int status_dirty;
static uint64_t updates, pixels, conversion_ns, max_conversion_ns;
static uint64_t next_diagnostic_check;

/* Verify the main ELF's build ID before interpreting any private address. */
static int identify_main(struct dl_phdr_info *info, size_t size, void *unused) {
    (void)size; (void)unused;
    if (info->dlpi_name && info->dlpi_name[0]) return 0;
    for (int i = 0; i < info->dlpi_phnum; i++) {
        const ElfW(Phdr) *ph = &info->dlpi_phdr[i];
        if (ph->p_type != PT_NOTE) continue;
        const uint8_t *p = (void *)(info->dlpi_addr + ph->p_vaddr);
        size_t remaining = ph->p_memsz;
        while (remaining >= sizeof(ElfW(Nhdr))) {
            ElfW(Nhdr) note;
            memcpy(&note, p, sizeof(note));
            size_t names = ((size_t)note.n_namesz + 3) & ~(size_t)3;
            size_t descs = ((size_t)note.n_descsz + 3) & ~(size_t)3;
            if (names > remaining - sizeof(note) ||
                descs > remaining - sizeof(note) - names) break;
            const uint8_t *name = p + sizeof(note), *desc = name + names;
            if (note.n_type == NT_GNU_BUILD_ID && note.n_namesz == 4 &&
                !memcmp(name, "GNU", 4) && note.n_descsz == sizeof(expected_build_id) &&
                !memcmp(desc, expected_build_id, sizeof(expected_build_id))) {
                app_base = info->dlpi_addr;
                admitted = 1;
            }
            size_t step = sizeof(note) + names + descs;
            p += step;
            remaining -= step;
        }
    }
    return 1;
}

__attribute__((constructor))
static void initialize(void) {
    real_new = (operator_new_fn)dlsym(RTLD_NEXT, "_Znwm");
    real_unlock = (mutex_unlock_fn)dlsym(RTLD_NEXT, "pthread_mutex_unlock");
    real_ioctl = (ioctl_fn)dlsym(RTLD_NEXT, "ioctl");
    real_ctor = (image_ctor)dlsym(RTLD_NEXT, "_ZN6QImageC1EPhiixNS_6FormatEPFvPvES2_");
    invoke_method = (invoke_method_fn)dlsym(RTLD_NEXT,
        "_ZN11QMetaObject16invokeMethodImplEP7QObjectPKcN2Qt14ConnectionTypeExPKPKvPKS3_PKPKN9QtPrivate18QMetaTypeInterfaceE");
    dl_iterate_phdr(identify_main, NULL);
    if (!admitted || !real_ctor || !real_unlock) {
        admitted = 0;
        return;
    }
    /* Check the actual call instructions as well as the ELF identity. */
    const uint32_t *ctor_call = (void *)(app_base + CTOR_PC - 4);
    const uint32_t *unlock_call = (void *)(app_base + UNLOCK_PC - 4);
    if (*ctor_call != 0x97e4d0f1u || *unlock_call != 0x97e4b4bcu) {
        admitted = 0;
        return;
    }
    /* A crash/restart must fall back to stock, not loop through the shim. */
    int fd = open(STATE_DIR "/armed", O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0600);
    if (fd < 0) {
        admitted = 0;
        fprintf(stderr, "remarkable darkmode: startup guard; using stock rendering\n");
        return;
    }
    close(fd);
    dark_unlock_site = app_base + UNLOCK_PC;
    trace_open();
    if (trace_ring) {
        dark_batch_site = app_base + BATCH_UNLOCK_PC;
        /* This allocation follows the first emission of one queued update. */
        const uint32_t *call = (void *)(app_base + FRAME_ASSOCIATION_PC - 4);
        if (real_new && *call == 0x97e4b3deu)
            dark_frame_site = app_base + FRAME_ASSOCIATION_PC;
    }
}

/* The menu bridge uses public Qt APIs. These guards restrict its only private
 * object pointer to the same admitted firmware as the display hook. */
__attribute__((visibility("hidden")))
int darkmode_ui_admitted(uintptr_t caller) {
    return admitted && caller == app_base + QML_CTOR_PC &&
           *(const uint32_t *)(app_base + QML_CTOR_PC - 4) == 0x97d0a083u;
}

__attribute__((visibility("hidden")))
int darkmode_is_dark(void) {
    return atomic_load_explicit(&dark_enabled, memory_order_relaxed);
}

__attribute__((visibility("hidden")))
int darkmode_can_toggle(void) {
    if (!admitted || !invoke_method ||
        !atomic_load_explicit(&shadow_ready, memory_order_acquire)) return 0;
    void *framebuffer = *(void **)(app_base + FRAMEBUFFER_POINTER);
    return framebuffer && *(uintptr_t *)framebuffer == app_base + FRAMEBUFFER_VTABLE;
}

__attribute__((visibility("hidden")))
int darkmode_set_dark(int enabled) {
    if (!darkmode_can_toggle()) return 0;
    enabled = enabled != 0;
    int previous = atomic_exchange_explicit(&dark_enabled, enabled, memory_order_relaxed);
    if (previous == enabled) return 1;
    atomic_store_explicit(&status_dirty, 1, memory_order_relaxed);
    void *framebuffer = *(void **)(app_base + FRAMEBUFFER_POINTER);
    const void *arguments[] = {NULL};
    const char *types[] = {NULL};
    const void *meta_types[] = {NULL};
    /* QueuedConnection runs the native full-refresh slot on its own thread.
     * The one array entry describes the void return, with zero arguments. */
    if (invoke_method(framebuffer, "clearGhosting", 2, 1, arguments, types, meta_types))
        return 1;
    atomic_store_explicit(&dark_enabled, previous, memory_order_relaxed);
    return 0;
}

void dark_image_ctor(void *, uint8_t *, int, int, long, int, void (*)(void *), void *)
    __asm__("_ZN6QImageC1EPhiixNS_6FormatEPFvPvES2_");

void dark_image_ctor(void *image, uint8_t *data, int w, int h, long bpl, int fmt,
                     void (*cleanup)(void *), void *opaque) {
    uintptr_t caller = (uintptr_t)__builtin_extract_return_addr(__builtin_return_address(0));
    if (!real_ctor)
        real_ctor = (image_ctor)dlsym(RTLD_NEXT, "_ZN6QImageC1EPhiixNS_6FormatEPFvPvES2_");
    if (!real_ctor) {
        /* Cannot construct an image correctly without the actual Qt function. */
        fprintf(stderr, "remarkable darkmode: QImage constructor unavailable\n");
        _exit(127);
    }
    int bytes = fmt == 4 ? 4 : 2;
    if (admitted && caller == app_base + CTOR_PC && !shadow &&
        (fmt == 4 || fmt == 7) && data && !cleanup && !opaque &&
        w > 0 && h > 0 && w <= 4096 && h <= 4096 &&
        bpl >= (long)w * bytes && bpl <= 32768 && bpl % 4 == 0 &&
        (size_t)bpl * (size_t)h <= 64 * 1024 * 1024) {
        uint8_t *copy = malloc((size_t)bpl * (size_t)h);
        if (copy) {
            memcpy(copy, data, (size_t)bpl * (size_t)h);
            width = w; height = h; format = fmt; stride = (size_t)bpl;
            panel = data; shadow = copy;
            /* Intentionally process-lifetime storage, like the original plane. */
            real_ctor(image, copy, w, h, bpl, fmt, cleanup, opaque);
            atomic_store_explicit(&shadow_ready, 1, memory_order_release);
            fprintf(stderr, "remarkable darkmode: shadow %dx%d, format %d, stride %ld\n",
                    w, h, fmt, bpl);
            return;
        }
    }
    real_ctor(image, data, w, h, bpl, fmt, cleanup, opaque);
}

static void report_active(void) {
    char tmp[256];
    snprintf(tmp, sizeof(tmp), STATE_DIR "/status.%ld.tmp", (long)getpid());
    FILE *f = fopen(tmp, "w");
    if (!f) return;
    fprintf(f, "{\"pid\":%ld,\"width\":%d,\"height\":%d,\"format\":%d,"
               "\"active\":true,\"dark\":%s,\"updates\":%llu,\"pixels\":%llu,"
               "\"conversionNanos\":%llu,\"maxConversionNanos\":%llu}\n",
            (long)getpid(), width, height, format, darkmode_is_dark() ? "true" : "false",
            (unsigned long long)updates,
            (unsigned long long)pixels, (unsigned long long)conversion_ns,
            (unsigned long long)max_conversion_ns);
    if (fclose(f) == 0) rename(tmp, STATE_DIR "/status.json");
}

/* Optional, explicitly requested diagnostic capture, consumed once per file.
 * PPM is easy to inspect without assuming a firmware-specific screenshot API. */
static void dump_plane(const char *path, const uint8_t *data) {
    FILE *f = fopen(path, "wb");
    if (!f) return;
    fprintf(f, "P6\n%d %d\n255\n", width, height);
    uint8_t row[4096 * 3];
    for (int y = 0; y < height; y++) {
        for (int x = 0; x < width; x++) {
            uint32_t pixel;
            if (format == 4) {
                pixel = ((const uint32_t *)(data + y * stride))[x];
            } else {
                uint16_t v = ((const uint16_t *)(data + y * stride))[x];
                pixel = ((((v >> 11) & 31) * 255 / 31) << 16) |
                        ((((v >> 5) & 63) * 255 / 63) << 8) | ((v & 31) * 255 / 31);
            }
            row[x * 3] = (uint8_t)(pixel >> 16);
            row[x * 3 + 1] = (uint8_t)(pixel >> 8);
            row[x * 3 + 2] = (uint8_t)pixel;
        }
        if (fwrite(row, 3, (size_t)width, f) != (size_t)width) break;
    }
    fclose(f);
}

/* The exact queueUpdate call has its normalized inclusive QRect at sp+0x168.
 * Capture the caller's SP before any compiler prologue. This tail call leaves
 * LR unchanged; C preserves all AAPCS64 callee-saved registers and returns
 * directly to the original caller. Other callers never dereference rect.
 * No private firmware function or instruction is replaced. */
__asm__(
    ".text\n"
    ".global pthread_mutex_unlock\n"
    ".type pthread_mutex_unlock, %function\n"
    "pthread_mutex_unlock:\n"
    "bti c\n"
    "adrp x16, dark_unlock_site\n"
    "ldr x16, [x16, :lo12:dark_unlock_site]\n"
    "cmp x30, x16\n"
    "b.eq 1f\n"
    "adrp x16, dark_batch_site\n"
    "ldr x16, [x16, :lo12:dark_batch_site]\n"
    "cmp x30, x16\n"
    "b.eq 1f\n"
    "adrp x16, real_unlock\n"
    "ldr x16, [x16, :lo12:real_unlock]\n"
    "cbz x16, 1f\n"
    "br x16\n"
    "1:\n"
    "mov x1, x30\n"
    "add x2, sp, #0x168\n"
    "b dark_mutex_unlock\n"
    ".size pthread_mutex_unlock, .-pthread_mutex_unlock\n"
);

/* Only this exact allocation follows framegen's first emission. x26 is the
 * update descriptor; capture it before a C prologue can reuse that register.
 * Ordinary allocations tail-call libstdc++ with the original LR and size. */
__asm__(
    ".text\n"
    ".global _Znwm\n"
    ".type _Znwm, %function\n"
    "_Znwm:\n"
    "bti c\n"
    "adrp x16, dark_frame_site\n"
    "ldr x16, [x16, :lo12:dark_frame_site]\n"
    "cmp x30, x16\n"
    "b.ne 1f\n"
    "cmp x0, #0xe8\n"
    "b.eq 2f\n"
    "1:\n"
    "adrp x16, real_new\n"
    "ldr x16, [x16, :lo12:real_new]\n"
    "cbz x16, 2f\n"
    "br x16\n"
    "2:\n"
    "mov x1, x30\n"
    "mov x2, x26\n"
    "b dark_operator_new\n"
    ".size _Znwm, .-_Znwm\n"
);

/* Forward the three ioctl argument registers without interpreting varargs.
 * The fourth argument captures the caller only for optional timing. */
__asm__(
    ".text\n"
    ".global ioctl\n"
    ".type ioctl, %function\n"
    "ioctl:\n"
    "bti c\n"
    "mov x3, x30\n"
    "b dark_ioctl\n"
    ".size ioctl, .-ioctl\n"
);

static uint64_t monotonic_ns(void) {
    struct timespec t;
    if (clock_gettime(CLOCK_MONOTONIC, &t) != 0) return 0;
    return (uint64_t)t.tv_sec * 1000000000u + (uint64_t)t.tv_nsec;
}

/* Event 6 values:
 * [0] update ID
 * [1] low32 first frame, high32 next frame after initial emission
 * [2] low16 emitted phase, next16 total phases, high32 flag bytes c0..c3
 * [3] low32 produced frontier, high32 next submission
 * [4] low32 last cleared/available frame, high32 reclamation frontier.
 * No coordinates, allocations, or firmware writes occur in this diagnostic. */
__attribute__((visibility("hidden")))
void *dark_operator_new(size_t size, uintptr_t caller, const uint8_t *update) {
    if (!real_new) real_new = (operator_new_fn)dlsym(RTLD_NEXT, "_Znwm");
    if (!real_new) _exit(127);
    if (admitted && caller == dark_frame_site && size == 0xe8 && trace_enabled()) {
        uint8_t *c = *(uint8_t **)(app_base + CONTROLLER_POINTER);
        if (c && update) {
            int saved_errno = errno;
            uint64_t frames = *(const uint32_t *)(update + 0x50) |
                ((uint64_t)*(const uint32_t *)(update + 0x4c) << 32);
            uint64_t phases_flags = *(const uint32_t *)(update + 0x54) |
                ((uint64_t)*(const uint32_t *)(update + 0xc0) << 32);
            uint64_t ready_submit = *(const uint32_t *)(c + 0x60) |
                ((uint64_t)*(const uint32_t *)(c + 0x4060) << 32);
            uint64_t cleared_reclaimed = *(const uint32_t *)(c + 0x5c) |
                ((uint64_t)*(const uint32_t *)(c + 0x4064) << 32);
            trace_emit(TRACE_FRAME_ASSOCIATION, monotonic_ns(),
                       *(const uint32_t *)(update + 0x48), frames, phases_flags,
                       ready_submit, cleared_reclaimed);
            errno = saved_errno;
        }
    }
    return real_new(size);
}

__attribute__((visibility("hidden")))
int dark_mutex_unlock(pthread_mutex_t *mutex, uintptr_t caller, const int32_t *rect) {
    if (!real_unlock) real_unlock = (mutex_unlock_fn)dlsym(RTLD_NEXT, "pthread_mutex_unlock");
    if (!real_unlock) _exit(127);
    if (admitted && caller == app_base + BATCH_UNLOCK_PC && trace_enabled()) {
        uint8_t *c = *(uint8_t **)(app_base + CONTROLLER_POINTER);
        if (c && (uint8_t *)mutex == c + 0xa0)
            trace_emit(TRACE_BATCH_RELEASE, monotonic_ns(), 0,
                       *(uint32_t *)(c + 0x60), *(uint32_t *)(c + 0x4060),
                       *(uint32_t *)(c + 0x4064), 0);
    }
    int result = real_unlock(mutex);
    int saved_errno = errno;
    if (!result && admitted && caller == app_base + UNLOCK_PC &&
        (uintptr_t)mutex == app_base + TEMPERATURE_MUTEX &&
        atomic_load_explicit(&shadow_ready, memory_order_acquire)) {
        void *controller = *(void **)(app_base + CONTROLLER_POINTER);
        if (controller && *(uint8_t **)((uint8_t *)controller + 0x4120) == panel) {
            uint64_t start = monotonic_ns();
            uint32_t update_id = 0;
            if (trace_enabled()) {
                const uint8_t *r = (const uint8_t *)rect;
                update_id = *(const uint32_t *)(r + 0x10);
                trace_emit(TRACE_QUEUE_BEFORE, start, update_id,
                           (uint64_t)(rect[2] - rect[0] + 1) * (rect[3] - rect[1] + 1),
                           (uint16_t)*(const int16_t *)(r + 0x50),
                           *(const uint32_t *)(r + 0x8c),
                           *(const uint16_t *)(r + 0x88));
            }
            uint64_t count = dark_copy_update_mode(panel, shadow, width, height, stride,
                                                   format, rect, darkmode_is_dark());
            uint64_t end = monotonic_ns();
            if (!count) { errno = saved_errno; return result; }
            trace_emit(TRACE_QUEUE_AFTER, end, update_id, count, end - start, 0, 0);
            uint64_t elapsed = end >= start ? end - start : 0;
            pixels += count;
            conversion_ns += elapsed;
            if (elapsed > max_conversion_ns) max_conversion_ns = elapsed;
            updates++;
            if (updates == 1 || atomic_exchange_explicit(&status_dirty, 0, memory_order_relaxed)) {
                report_active();
                fprintf(stderr, "remarkable darkmode: bounded display transform active\n");
            }
            /* Diagnostics must not issue a syscall for every pen sample. */
            if (end >= next_diagnostic_check) {
                next_diagnostic_check = end + 100000000;
                if (unlink(STATE_DIR "/capture") == 0) {
                    dump_plane(STATE_DIR "/source.ppm", shadow);
                    dump_plane(STATE_DIR "/display.ppm", panel);
                    report_active();
                }
            }
        }
    }
    errno = saved_errno;
    return result;
}

__attribute__((visibility("hidden")))
int dark_ioctl(int fd, unsigned long request, void *arg, uintptr_t caller) {
    if (!real_ioctl) real_ioctl = (ioctl_fn)dlsym(RTLD_NEXT, "ioctl");
    if (!real_ioctl) { errno = ENOSYS; return -1; }
    if (!admitted || caller != app_base + COMMIT_PC || !trace_enabled())
        return real_ioctl(fd, request, arg);
    uint8_t *c = *(uint8_t **)(app_base + CONTROLLER_POINTER);
    if (!c) return real_ioctl(fd, request, arg);
    uint64_t start = monotonic_ns();
    trace_emit(TRACE_COMMIT_BEFORE, start, request, fd,
               *(uint32_t *)(c + 0x60), *(uint32_t *)(c + 0x4060), *(uint32_t *)(c + 0x4064));
    int result = real_ioctl(fd, request, arg);
    int saved_errno = errno;
    uint64_t end = monotonic_ns();
    trace_emit(TRACE_COMMIT_AFTER, end, (uint64_t)(int64_t)result, end - start,
               *(uint32_t *)(c + 0x60), *(uint32_t *)(c + 0x4060), *(uint32_t *)(c + 0x4064));
    errno = saved_errno;
    return result;
}
