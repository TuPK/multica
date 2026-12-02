// Table and card classes for data tables. Astryx cells clip at max-width 0,
// split words via word-break: break-word (which collapses min-content to 1
// glyph), and truncate badges/headers. These overrides keep columns at their
// min-widths and headers single-line, scrolling horizontally when wider.
export const DATA_TABLE_CLASS =
  "[&_td]:max-w-none [&_td]:[word-break:normal] [&_td_.astryx-badge]:max-w-none [&_td_.astryx-badge]:shrink-0 [&_th]:max-w-none [&_th]:whitespace-nowrap";

export const DATA_TABLE_CARD_CLASS = `overflow-x-auto ${DATA_TABLE_CLASS}`;
