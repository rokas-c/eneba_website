import test from "node:test";
import assert from "node:assert/strict";
import { localReturnPath } from "./src/returnPath.ts";

test("login returns only to a local path", () => {
  const origin = "https://shop.invalid";
  for (const path of ["//other.invalid", "/\\other.invalid", "/\t/other.invalid", "/a/..//other.invalid", "https://other.invalid"]) {
    assert.equal(localReturnPath(path, origin), "/store");
  }
  assert.equal(localReturnPath("/checkout?q=1#cart", origin), "/checkout?q=1#cart");
});
