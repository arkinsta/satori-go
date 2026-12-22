// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's crates/layout/src/shape.rs.
//! Text shaping with HarfRust.

use crate::{bytes, words};
use cssparser::{ParseError, Parser};
use harfrust::{Buffer, Direction, Feature, Font, ShapeOptions, ShaperFont, Tag};

/// Loads a TrueType or OpenType font and returns its handle, or 0.
///
/// # Safety
/// `ptr` must hold `len` bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn sg_font_new(ptr: *const u8, len: usize) -> *mut Font {
    match Font::new(unsafe { bytes(ptr, len) }.to_vec(), 0) {
        Some(font) => Box::into_raw(Box::new(font)),
        None => std::ptr::null_mut(),
    }
}

/// # Safety
/// `font` must come from `sg_font_new`, and not be used afterwards.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn sg_font_free(font: *mut Font) {
    drop(unsafe { Box::from_raw(font) });
}

/// Shapes UTF-8 `text` with the features of a `font-feature-settings` value.
/// `direction` is 0 to guess it, 1 for left to right and 2 for right to left.
/// Returns 6 `i32`s for each glyph: its id, the byte index of its cluster, its
/// advances and its offsets, in font units; or 0 if it can't be shaped.
///
/// # Safety
/// `font` must come from `sg_font_new`, and the pointers hold their lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn sg_font_shape(
    font: *const Font,
    text: *const u8,
    text_len: usize,
    features: *const u8,
    features_len: usize,
    direction: u32,
) -> u64 {
    let text = String::from_utf8_lossy(unsafe { bytes(text, text_len) });
    let features = String::from_utf8_lossy(unsafe { bytes(features, features_len) });
    let features = font_features(&features);
    let mut buffer = Buffer::new();
    buffer.push_str(&text);
    buffer.guess_segment_properties();
    match direction {
        1 => buffer.set_direction(Direction::LeftToRight),
        2 => buffer.set_direction(Direction::RightToLeft),
        _ => {}
    }
    let shaped = harfrust::shape(
        &ShaperFont::new(unsafe { &*font }),
        &mut buffer,
        ShapeOptions::new().features(&features),
    );
    if shaped.is_err() {
        return 0;
    }
    words(
        buffer
            .glyph_infos()
            .iter()
            .zip(buffer.glyph_positions())
            .flat_map(|(info, position)| {
                [
                    info.glyph_id as i32,
                    info.cluster as i32,
                    position.x_advance,
                    position.y_advance,
                    position.x_offset,
                    position.y_offset,
                ]
            })
            .map(i32::to_le_bytes),
    )
}

/// Parses a `font-feature-settings` value. `normal` and invalid values, which
/// would make the declaration invalid, have no features.
/// https://drafts.csswg.org/css-fonts/#font-feature-settings-prop
fn font_features(value: &str) -> Vec<Feature> {
    Parser::new(value)
        .parse_entirely(|input| input.parse_comma_separated(font_feature))
        .unwrap_or_default()
}

/// `<opentype-tag> [ <integer [0,∞]> | on | off ]?`
fn font_feature(input: &mut Parser) -> Result<Feature, ParseError<()>> {
    // 4 characters from U+20 to U+7E.
    let tag = <[u8; 4]>::try_from(input.expect_string()?.as_bytes())
        .ok()
        .filter(|tag| tag.iter().all(|byte| (0x20..=0x7e).contains(byte)))
        .ok_or(ParseError::custom(()))?;
    let value = if let Ok(value) = input.try_parse(Parser::expect_integer) {
        u32::try_from(value).map_err(|_| ParseError::custom(()))?
    } else if input
        .try_parse(|input| input.expect_ident_matching("off"))
        .is_ok()
    {
        0
    } else {
        let _ = input.try_parse(|input| input.expect_ident_matching("on"));
        1
    };
    Ok(Feature::new(Tag::new(&tag), value, ..))
}
