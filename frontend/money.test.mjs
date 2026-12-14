import test from "node:test";
import assert from "node:assert/strict";
import { biggestDiscountFirst, compareCents, cents, decimal, formatCents, moneyJSON, roundedRatio } from "./src/money.ts";

test("exact inputs, cart sums, bonuses and currency display", () => {
  assert.equal(decimal(cents("0.10") + cents("0.20")), "0.30");
  assert.equal(cents("99999999.99"), 9999999999n);
  for (const invalid of ["-1", "1.001", "1.000", "1e2", "100000000", ""]) {
    assert.equal(cents(invalid), null);
  }
  assert.equal(roundedRatio(503n, 1n, 5n), 101n);
  assert.equal(roundedRatio(10n, 85n, 100n), 9n);
  assert.equal(formatCents(30n, "EUR", "en-US"), "€0.30");
  assert.equal(formatCents(9007199254740993n, "USD", "en-US"), "$90,071,992,547,409.93");
});

test("decode money without converting counts or losing aggregate precision", async () => {
  const data = await moneyJSON(new Response('{"orders":3,"revenue":"90071992547409.93","items":[{"price":"0.10","targetPrice":null}]}'));
  assert.equal(data.revenue, 9007199254740993n);
  assert.equal(data.orders, 3);
  assert.equal(data.items[0].price, 10n);
  assert.equal(data.items[0].targetPrice, null);
  await assert.rejects(moneyJSON(new Response('{"amount":"5.001"}')));
});

test("sort prices and discounts before display rounding", () => {
  const small = { price: 99999n, previousPrice: 100000n };
  const larger = { price: 99998n, previousPrice: 100000n };
  assert.equal(biggestDiscountFirst(small, larger), 1);
  assert.equal(biggestDiscountFirst(small, { price: 1n, previousPrice: null }), -1);
  assert.equal(biggestDiscountFirst(small, { price: 199998n, previousPrice: 200000n }), 0);
  assert.equal(compareCents(9007199254740993n, 9007199254740992n), 1);
});
