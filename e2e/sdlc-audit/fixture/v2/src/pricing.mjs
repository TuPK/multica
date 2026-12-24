export const DISCOUNT_FROM = 1_000_000;
export const DISCOUNT_RATE = 0.15;

export function totalAfterDiscount(total) {
  return total >= DISCOUNT_FROM ? Math.round(total * (1 - DISCOUNT_RATE)) : total;
}
