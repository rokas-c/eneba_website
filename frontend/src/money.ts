// The API transports major units as decimal strings. UI models hold bigint cents.
const moneyFields = new Set([
  "price", "total", "amount", "balance", "deposit", "bonus", "credited", "revenue",
  "targetPrice", "previousPrice", "lowestPrice", "averagePrice", "highestPrice",
  "currentLowest", "currentHighest", "currentAverage", "historicalLowest",
  "historicalHighest", "averageRecordedPrice", "previousRecordedPrice",
]);

export function cents(value: string): bigint | null {
  if (!/^\d{1,8}(?:\.\d{1,2})?$/.test(value)) return null;
  const [whole, fraction = ""] = value.split(".");
  return BigInt(whole + fraction.padEnd(2, "0"));
}

export async function moneyJSON(response: Response) {
  return JSON.parse(await response.text(), (key, value) => {
    if (value === null || !moneyFields.has(key)) return value;
    if (typeof value !== "string") throw new Error("Expected an exact monetary amount");
    // Dashboard sums may exceed the single-order limit.
    if (key === "revenue" && /^\d+\.\d{2}$/.test(value)) return BigInt(value.replace(".", ""));
    const parsed = cents(value);
    if (parsed === null) throw new Error("Invalid monetary amount");
    return parsed;
  });
}

export function decimal(value: bigint) {
  return String(value / 100n) + "." + String(value % 100n).padStart(2, "0");
}

export function formatCents(value: bigint, currency: string, locale: string) {
  const formatter = new Intl.NumberFormat(locale, { style: "currency", currency, minimumFractionDigits: 2, maximumFractionDigits: 2 });
  return formatter.formatToParts(value / 100n)
    .map(part => part.type === "fraction" ? String(value % 100n).padStart(2, "0") : part.value).join("");
}

// All operands are nonnegative. Round half up only at the final minor unit.
export function roundedRatio(value: bigint, numerator: bigint, denominator: bigint) {
  return (value * numerator + denominator / 2n) / denominator;
}

export function bounds(values: bigint[]) {
  let min = values[0] ?? 0n, max = min;
  for (const value of values) {
    if (value < min) min = value;
    if (value > max) max = value;
  }
  return { min, max };
}

export function compareCents(a: bigint, b: bigint) {
  return a < b ? -1 : a > b ? 1 : 0;
}

type PricePair = { price: bigint; previousPrice: bigint | null };

// Compare savings as fractions before rounding percentages for display.
export function biggestDiscountFirst(a: PricePair, b: PricePair) {
  const baseA = a.previousPrice ?? 0n;
  const baseB = b.previousPrice ?? 0n;
  const dropA = baseA > a.price ? baseA - a.price : 0n;
  const dropB = baseB > b.price ? baseB - b.price : 0n;
  return compareCents(dropB * (baseA || 1n), dropA * (baseB || 1n));
}
