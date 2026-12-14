import assert from "node:assert/strict";
import { test } from "node:test";
import { getInvoiceExpirySeconds } from "./invoice-expiry";

test("rounds up fractional seconds and adds the safety buffer", () => {
  assert.equal(getInvoiceExpirySeconds(120_001, 0), 181);
});

test("returns zero when the deadline has passed", () => {
  assert.equal(getInvoiceExpirySeconds(99_999, 100_000), 0);
});

test("returns zero for invalid timestamps", () => {
  assert.equal(getInvoiceExpirySeconds(Number.NaN, 0), 0);
});
