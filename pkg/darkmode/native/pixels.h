#ifndef REMARKABLE_DARKMODE_PIXELS_H
#define REMARKABLE_DARKMODE_PIXELS_H
#include <stddef.h>
#include <stdint.h>
#include <string.h>
#if defined(__ARM_NEON)
#include <arm_neon.h>
#endif

/* Reflect HSL lightness: keep hue/chroma, swap black and white.
 * Unlike RGB negation, a red pen stays red. RGB32's high byte is preserved. */
static inline uint32_t dark_rgb(uint32_t pixel) {
    int r = (pixel >> 16) & 255, g = (pixel >> 8) & 255, b = pixel & 255;
    int hi = r > g ? r : g;
    if (b > hi) hi = b;
    int lo = r < g ? r : g;
    if (b < lo) lo = b;
    int shift = 255 - hi - lo;
    return (pixel & 0xff000000u) | ((uint32_t)(r + shift) << 16) |
           ((uint32_t)(g + shift) << 8) | (uint32_t)(b + shift);
}

static inline uint16_t dark_rgb565(uint16_t pixel) {
    unsigned r = (pixel >> 11) & 31, g = (pixel >> 5) & 63, b = pixel & 31;
    uint32_t rgb = ((r * 255 / 31) << 16) | ((g * 255 / 63) << 8) | (b * 255 / 31);
    rgb = dark_rgb(rgb);
    return (uint16_t)((((rgb >> 16) & 255) * 31 / 255 << 11) |
                      (((rgb >> 8) & 255) * 63 / 255 << 5) |
                      ((rgb & 255) * 31 / 255));
}

/* Inclusive bounds, clipped before computing any source/destination pointer. */
static inline uint64_t dark_copy_rect_mode(uint8_t *dst, const uint8_t *src,
                                          int width, int height, size_t stride, int format,
                                          int left, int top, int right, int bottom,
                                          int invert) {
    if (left < 0) left = 0;
    if (top < 0) top = 0;
    if (right >= width) right = width - 1;
    if (bottom >= height) bottom = height - 1;
    if (left > right || top > bottom) return 0;
    uint64_t count = (uint64_t)(right - left + 1) * (uint64_t)(bottom - top + 1);
    if (!invert) {
        size_t pixel_size = format == 4 ? sizeof(uint32_t) : sizeof(uint16_t);
        size_t offset = (size_t)left * pixel_size;
        size_t length = (size_t)(right - left + 1) * pixel_size;
        for (int y = top; y <= bottom; y++) {
            memcpy(dst + y * stride + offset, src + y * stride + offset, length);
        }
        return count;
    }
    for (int y = top; y <= bottom; y++) {
        if (format == 4) {
            uint32_t *out = (uint32_t *)(dst + y * stride);
            const uint32_t *in = (const uint32_t *)(src + y * stride);
            int x = left;
#if defined(__ARM_NEON)
            for (; x + 15 <= right; x += 16) {
                uint8x16x4_t p = vld4q_u8((const uint8_t *)(in + x));
                uint8x16_t hi = vmaxq_u8(vmaxq_u8(p.val[0], p.val[1]), p.val[2]);
                uint8x16_t lo = vminq_u8(vminq_u8(p.val[0], p.val[1]), p.val[2]);
                /* Modular byte addition handles negative shifts exactly. */
                uint8x16_t shift = vsubq_u8(vsubq_u8(vdupq_n_u8(255), hi), lo);
                p.val[0] = vaddq_u8(p.val[0], shift);
                p.val[1] = vaddq_u8(p.val[1], shift);
                p.val[2] = vaddq_u8(p.val[2], shift);
                vst4q_u8((uint8_t *)(out + x), p);
            }
#endif
            for (; x <= right; x++) out[x] = dark_rgb(in[x]);
        } else {
            uint16_t *out = (uint16_t *)(dst + y * stride);
            const uint16_t *in = (const uint16_t *)(src + y * stride);
            for (int x = left; x <= right; x++) out[x] = dark_rgb565(in[x]);
        }
    }
    return count;
}

static inline uint64_t dark_copy_rect(uint8_t *dst, const uint8_t *src,
                                     int width, int height, size_t stride, int format,
                                     int left, int top, int right, int bottom) {
    return dark_copy_rect_mode(dst, src, width, height, stride, format,
                               left, top, right, bottom, 1);
}

static inline void dark_copy(uint8_t *dst, const uint8_t *src,
                             int width, int height, size_t stride, int format) {
    dark_copy_rect(dst, src, width, height, stride, format, 0, 0, width - 1, height - 1);
}

/* Mode 17 classifies 16x16 tiles before conversion, including one RGB pixel
 * immediately left of each tile. Conversion also reads 8-pixel groups starting
 * at the original left edge (which is only 4-aligned). Cover both read ranges.
 * Padding beyond the visible image remains unchanged, as in full dark_copy. */
static inline uint64_t dark_copy_update_mode(uint8_t *dst, const uint8_t *src,
                                            int width, int height, size_t stride, int format,
                                            const int32_t rect[4], int invert) {
    int left = rect[0], top = rect[1], right = rect[2], bottom = rect[3];
    if (left < 0 || top < 0 || left > right || top > bottom ||
        right >= width || bottom >= height) return 0;
    int vector_end = left + ((right - left + 8) & ~7);
    left &= ~15;
    if (left > 0) left--;
    top &= ~15;
    right = (right + 16) & ~15;
    if (right < vector_end) right = vector_end;
    right--;
    bottom = ((bottom + 16) & ~15) - 1;
    return dark_copy_rect_mode(dst, src, width, height, stride, format,
                               left, top, right, bottom, invert);
}

static inline uint64_t dark_copy_update(uint8_t *dst, const uint8_t *src,
                                       int width, int height, size_t stride, int format,
                                       const int32_t rect[4]) {
    return dark_copy_update_mode(dst, src, width, height, stride, format, rect, 1);
}
#endif
