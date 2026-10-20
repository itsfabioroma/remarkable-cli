#ifndef REMARKABLE_DARKMODE_TRACE_H
#define REMARKABLE_DARKMODE_TRACE_H
#include <sys/mman.h>

/* Optional /run-only diagnostic ring. No files are accessed per event, and
 * no document/pen-coordinate data is recorded. Enable before UI startup by
 * creating STATE_DIR/trace-enable. A reader may atomically clear enabled. */
enum { TRACE_CAPACITY = 65536 };
enum { TRACE_QUEUE_BEFORE = 1, TRACE_QUEUE_AFTER, TRACE_BATCH_RELEASE,
       TRACE_COMMIT_BEFORE, TRACE_COMMIT_AFTER, TRACE_FRAME_ASSOCIATION };
struct trace_record {
    _Atomic uint64_t sequence;
    uint64_t time_ns;
    uint64_t values[5];
    uint32_t event, reserved;
};
struct trace_header {
    uint64_t magic;
    uint32_t version, capacity;
    _Atomic uint32_t enabled;
    uint32_t reserved;
    _Atomic uint64_t next;
    uint8_t padding[32];
};
struct trace_ring {
    struct trace_header header;
    struct trace_record records[TRACE_CAPACITY];
};
_Static_assert(sizeof(struct trace_record) == 64, "trace record ABI");
_Static_assert(sizeof(struct trace_header) == 64, "trace header ABI");
static struct trace_ring *trace_ring;
static void trace_open(void) {
    if (access(STATE_DIR "/trace-enable", F_OK) != 0) return;
    int fd = open(STATE_DIR "/trace.bin", O_RDWR | O_CREAT | O_TRUNC | O_CLOEXEC, 0600);
    if (fd < 0) return;
    if (ftruncate(fd, sizeof(struct trace_ring)) == 0) {
        void *p = mmap(NULL, sizeof(struct trace_ring), PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
        if (p != MAP_FAILED) {
            trace_ring = p;
            trace_ring->header.magic = UINT64_C(0x4441524b54524345);
            trace_ring->header.version = 1;
            trace_ring->header.capacity = TRACE_CAPACITY;
            atomic_store_explicit(&trace_ring->header.enabled, 1, memory_order_release);
        }
    }
    close(fd);
}
static int trace_enabled(void) {
    return trace_ring && atomic_load_explicit(&trace_ring->header.enabled, memory_order_relaxed);
}
static void trace_emit(uint32_t event, uint64_t time_ns, uint64_t a, uint64_t b,
                       uint64_t c, uint64_t d, uint64_t e) {
    if (!trace_enabled()) return;
    uint64_t index = atomic_fetch_add_explicit(&trace_ring->header.next, 1, memory_order_relaxed);
    struct trace_record *r = &trace_ring->records[index % TRACE_CAPACITY];
    atomic_store_explicit(&r->sequence, 0, memory_order_release);
    r->time_ns = time_ns;
    r->values[0] = a; r->values[1] = b; r->values[2] = c; r->values[3] = d; r->values[4] = e;
    r->event = event;
    atomic_store_explicit(&r->sequence, index + 1, memory_order_release);
}
#endif
