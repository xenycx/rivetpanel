-- Generated bot pages gain a layout document (1.23.0): theme preset, fonts,
-- background, density, hero links, group order and per-widget overrides.
-- Additive: existing pages get '{}', which renders with the defaults.
ALTER TABLE sites ADD COLUMN page_layout TEXT NOT NULL DEFAULT '{}'
    CHECK (length(page_layout) <= 32768 AND json_valid(page_layout));
