#ifdef NDEBUG
#undef NDEBUG
#endif
#include <assert.h>
#include <limits.h>
#include <string.h>
#include "pixels.h"

static void check_regions(int invert) {
    enum { W = 133, H = 19, PITCH = 140 };
    uint32_t src[PITCH * H], saved[PITCH * H], dst[PITCH * H];
    uint32_t seed = 7;
    for (size_t i = 0; i < PITCH * H; i++) {
        seed = seed * 1664525u + 1013904223u;
        src[i] = seed;
    }
    memcpy(saved, src, sizeof(src));
    const int regions[][4] = {
        {3, 2, 70, 5}, {0, 0, W - 1, H - 1}, {W - 1, H - 1, W - 1, H - 1},
        {INT_MIN, INT_MIN, INT_MAX, INT_MAX}, {-10, -10, 0, 0},
        {0, 0, -1, -1}, {W, H, INT_MAX, INT_MAX}, {70, 5, 3, 2}
    };
    for (size_t r = 0; r < sizeof(regions) / sizeof(regions[0]); r++) {
        memset(dst, 0x5a, sizeof(dst));
        const int *q = regions[r];
        uint64_t count = invert ?
            dark_copy_rect((uint8_t *)dst, (const uint8_t *)src,
                           W, H, PITCH * 4, 4, q[0], q[1], q[2], q[3]) :
            dark_copy_rect_mode((uint8_t *)dst, (const uint8_t *)src,
                                W, H, PITCH * 4, 4, q[0], q[1], q[2], q[3], 0);
        uint64_t expected_count = 0;
        for (int y = 0; y < H; y++) for (int x = 0; x < PITCH; x++) {
            int touched = x < W && x >= q[0] && y >= q[1] && x <= q[2] && y <= q[3];
            uint32_t pixel = src[y * PITCH + x];
            uint32_t expected = touched ? (invert ? dark_rgb(pixel) : pixel) : 0x5a5a5a5a;
            assert(dst[y * PITCH + x] == expected);
            expected_count += touched;
        }
        assert(count == expected_count);
        assert(memcmp(src, saved, sizeof(src)) == 0);
    }
}

static void check_update_coverage(int invert) {
    enum { W = 133, H = 19, PITCH = 140 };
    uint32_t src[PITCH * H], dst[PITCH * H];
    for (int i = 0; i < PITCH * H; i++) src[i] = 0xff000000u | (uint32_t)(i * 345);
    const struct {
        int32_t request[4];
        int coverage[4];
    } cases[] = {
        /* Four-aligned start: SIMD reaches beyond the 16-pixel tile. */
        {{4, 2, 15, 3}, {0, 0, 19, 15}},
        /* Prepass reads pixel immediately left of its first tile. */
        {{20, 16, 31, 17}, {15, 16, 35, 18}},
        /* Full visible width, clipped without touching stride padding. */
        {{0, 0, 132, 18}, {0, 0, 132, 18}},
        {{132, 18, 132, 18}, {127, 16, 132, 18}},
        {{32, 4, 35, 5}, {31, 0, 47, 15}}
    };
    for (size_t c = 0; c < sizeof(cases) / sizeof(cases[0]); c++) {
        memset(dst, 0x5a, sizeof(dst));
        uint64_t count = invert ?
            dark_copy_update((uint8_t *)dst, (const uint8_t *)src,
                             W, H, PITCH * 4, 4, cases[c].request) :
            dark_copy_update_mode((uint8_t *)dst, (const uint8_t *)src,
                                  W, H, PITCH * 4, 4, cases[c].request, 0);
        const int *q = cases[c].coverage;
        assert(count == (uint64_t)(q[2] - q[0] + 1) * (q[3] - q[1] + 1));
        for (int y = 0; y < H; y++) for (int x = 0; x < PITCH; x++) {
            int covered = x >= q[0] && x <= q[2] && y >= q[1] && y <= q[3];
            uint32_t pixel = src[y * PITCH + x];
            assert(dst[y * PITCH + x] == (covered ? (invert ? dark_rgb(pixel) : pixel) : 0x5a5a5a5a));
        }
    }
    const int32_t invalid[][4] = {{-1, 0, 4, 4}, {0, 0, W, H}, {4, 4, 0, 0}};
    for (size_t c = 0; c < sizeof(invalid) / sizeof(invalid[0]); c++) {
        memset(dst, 0x5a, sizeof(dst));
        assert(dark_copy_update_mode((uint8_t *)dst, (const uint8_t *)src,
                                    W, H, PITCH * 4, 4, invalid[c], invert) == 0);
        for (int i = 0; i < PITCH * H; i++) assert(dst[i] == 0x5a5a5a5a);
    }
}

static void check_light_rgb565(void) {
    enum { W = 37, H = 19, PITCH = 42 };
    uint16_t src[PITCH * H], saved[PITCH * H], dst[PITCH * H];
    for (int i = 0; i < PITCH * H; i++) src[i] = (uint16_t)(i * 97);
    memcpy(saved, src, sizeof(src));
    const int32_t request[4] = {20, 16, 31, 17};
    for (int update = 0; update <= 1; update++) {
        memset(dst, 0x5a, sizeof(dst));
        uint64_t count = update ?
            dark_copy_update_mode((uint8_t *)dst, (const uint8_t *)src,
                                  W, H, sizeof(src[0]) * PITCH, 7, request, 0) :
            dark_copy_rect_mode((uint8_t *)dst, (const uint8_t *)src,
                                W, H, sizeof(src[0]) * PITCH, 7, -4, 16, W + 8, H + 4, 0);
        int left = update ? 15 : 0, right = update ? 35 : W - 1;
        assert(count == (uint64_t)(right - left + 1) * 3);
        for (int y = 0; y < H; y++) for (int x = 0; x < PITCH; x++) {
            int covered = y >= 16 && x >= left && x <= right;
            assert(dst[y * PITCH + x] == (covered ? src[y * PITCH + x] : 0x5a5a));
        }
        assert(memcmp(src, saved, sizeof(src)) == 0);
    }
}

int main(void) {
    check_regions(0);
    check_regions(1);
    check_update_coverage(0);
    check_update_coverage(1);
    check_light_rgb565();
    assert(dark_rgb(0xff000000) == 0xffffffff);
    assert(dark_rgb(0xffffffff) == 0xff000000);
    assert(dark_rgb(0xffff0000) == 0xffff0000);
    assert(dark_rgb(0xff00ff00) == 0xff00ff00);
    assert(dark_rgb(0xff0000ff) == 0xff0000ff);
    for (uint32_t v = 0; v < 0x1000000; v += 113) {
        assert(dark_rgb(dark_rgb(v)) == v);
        assert((dark_rgb(v | 0xab000000) >> 24) == 0xab);
    }
    assert(dark_rgb565(0) == 0xffff);
    assert(dark_rgb565(0xffff) == 0);
    assert(dark_rgb565(0xf800) == 0xf800);
    uint32_t src[] = {0xff000000, 0xffffffff, 0xdeadbeef, 0xffff0000, 0xff808080, 0xdeadbeef};
    uint32_t copy[6], out[6];
    memcpy(copy, src, sizeof(src));
    memset(out, 0x33, sizeof(out));
    dark_copy((uint8_t *)out, (const uint8_t *)src, 2, 2, 12, 4);
    assert(out[0] == 0xffffffff && out[1] == 0xff000000);
    assert(out[3] == 0xffff0000 && out[4] == 0xff7f7f7f);
    assert(out[2] == 0x33333333 && out[5] == 0x33333333);
    assert(memcmp(src, copy, sizeof(src)) == 0);
    uint16_t src16[] = {0, 0xffff, 0x1234, 0x1234, 0xf800, 0, 0x5678, 0x5678};
    uint16_t dst16[8];
    memset(dst16, 0x33, sizeof(dst16));
    dark_copy((uint8_t *)dst16, (const uint8_t *)src16, 2, 2, 8, 7);
    assert(dst16[0] == 0xffff && dst16[1] == 0);
    assert(dst16[4] == 0xf800 && dst16[5] == 0xffff);
    assert(dst16[2] == 0x3333 && dst16[6] == 0x3333);
    return 0;
}
