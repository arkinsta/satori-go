// SPDX-License-Identifier: MPL-2.0
//! resvg behind a plain C ABI. The module has no imports: it can't read files,
//! open sockets or see the clock.

use resvg::{tiny_skia, usvg};
use std::alloc::{Layout, alloc, dealloc};

const E_PARSE: i32 = 1;
const E_SIZE: i32 = 2;

#[unsafe(no_mangle)]
pub extern "C" fn sg_alloc(len: usize) -> *mut u8 {
    match Layout::from_size_align(len.max(1), 8) {
        Ok(layout) => unsafe { alloc(layout) },
        Err(_) => std::ptr::null_mut(),
    }
}

/// # Safety
/// `ptr` must come from `sg_alloc` with the same `len`.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn sg_free(ptr: *mut u8, len: usize) {
    if let Ok(layout) = Layout::from_size_align(len.max(1), 8) {
        unsafe { dealloc(ptr, layout) }
    }
}

/// Draws `svg`, stretched to `width` by `height` px, into `out`, which holds
/// `width * height * 4` bytes of straight-alpha RGBA. `background` is
/// 0xRRGGBBAA. Returns 0, or an error code.
///
/// # Safety
/// The pointers must come from `sg_alloc` and hold the given sizes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn sg_render(
    svg: *const u8,
    svg_len: usize,
    width: u32,
    height: u32,
    background: u32,
    out: *mut u8,
) -> i32 {
    let data = unsafe { std::slice::from_raw_parts(svg, svg_len) };
    let resolvers = usvg::Resolvers {
        image_href: usvg::ImageHrefResolver {
            resolve_data: usvg::ImageHrefResolver::default_data_resolver(),
            // Only embedded images are drawn, never paths or URLs.
            resolve_string: Box::new(|_, _, _| None),
        },
    };
    let Ok(tree) = usvg::Tree::from_data(data, &usvg::Options::default(), &resolvers) else {
        return E_PARSE;
    };
    let bytes = width as usize * height as usize * 4;
    let buffer = unsafe { std::slice::from_raw_parts_mut(out, bytes) };
    buffer.fill(0);
    {
        let Some(mut pixmap) = tiny_skia::PixmapMut::from_bytes(buffer, width, height) else {
            return E_SIZE;
        };
        let [r, g, b, a] = background.to_be_bytes();
        if a > 0 {
            pixmap.fill(tiny_skia::Color::from_rgba8(r, g, b, a));
        }
        let size = tree.size();
        let transform = tiny_skia::Transform::from_scale(
            width as f32 / size.width(),
            height as f32 / size.height(),
        );
        resvg::render(&tree, transform, &mut pixmap);
    }
    for pixel in buffer.chunks_exact_mut(4) {
        let a = pixel[3] as u32;
        if a != 0 && a != 255 {
            for c in &mut pixel[..3] {
                *c = ((*c as u32 * 255 + a / 2) / a).min(255) as u8;
            }
        }
    }
    0
}
