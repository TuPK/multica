// Card classes for the data tables. Astryx cells are clipped at max-width 0 and
// header text does not wrap, so a column's width request is ignored and the
// columns collapse. These overrides let each column take its width class and let
// header labels wrap; the card scrolls sideways when the columns are wider than it.
export const DATA_TABLE_CARD_CLASS = "overflow-x-auto [&_td]:max-w-none [&_th]:max-w-none [&_th]:whitespace-normal";
