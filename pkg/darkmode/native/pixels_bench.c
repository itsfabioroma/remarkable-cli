#define _POSIX_C_SOURCE 200809L
#ifdef NDEBUG
#undef NDEBUG
#endif
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>
#include "pixels.h"

enum { WIDTH = 1620, HEIGHT = 2160, STRIDE = 1632 * 4 };

/* The original whole-screen kernel, for comparison in the same process. */
__attribute__((noinline))
static void original(uint8_t *dst, const uint8_t *src) {
    for (int y = 0; y < HEIGHT; y++) {
        uint32_t *out = (uint32_t *)(dst + y * STRIDE);
        const uint32_t *in = (const uint32_t *)(src + y * STRIDE);
        for (int x = 0; x < WIDTH; x++) out[x] = dark_rgb(in[x]);
    }
}

static double seconds(void) {
    struct timespec t;
    assert(clock_gettime(CLOCK_MONOTONIC, &t) == 0);
    return t.tv_sec + t.tv_nsec / 1e9;
}

int main(void) {
    uint8_t *src = malloc(STRIDE * HEIGHT), *dst = malloc(STRIDE * HEIGHT);
    assert(src && dst);
    for (size_t i = 0; i < STRIDE * HEIGHT; i++) src[i] = (uint8_t)(i * 37);
    double start = seconds();
    for (int i = 0; i < 30; i++) original(dst, src);
    printf("original full screen: %.3f ms\n", (seconds() - start) * 1000 / 30);
    start = seconds();
    for (int i = 0; i < 30; i++) dark_copy(dst, src, WIDTH, HEIGHT, STRIDE, 4);
    printf("vectorized full screen: %.3f ms\n", (seconds() - start) * 1000 / 30);
    const int32_t rects[][4] = {{300, 800, 347, 847}, {300, 800, 499, 831}, {0, 0, 1619, 2159}};
    for (size_t r = 0; r < sizeof(rects) / sizeof(rects[0]); r++) {
        int n = r == 2 ? 30 : 2000;
        uint64_t pixels = 0;
        start = seconds();
        for (int i = 0; i < n; i++)
            pixels += dark_copy_update(dst, src, WIDTH, HEIGHT, STRIDE, 4, rects[r]);
        printf("request %dx%d: %.3f ms, %llu pixels including read margins\n",
               rects[r][2] - rects[r][0] + 1, rects[r][3] - rects[r][1] + 1,
               (seconds() - start) * 1000 / n, (unsigned long long)(pixels / n));
    }
    printf("output checksum sample: %u\n", dst[100]);
    free(src);
    free(dst);
    return 0;
}
