import assert from "node:assert/strict";
import test from "node:test";
import { documentMask } from "../dist/mask.js";

test("masks distinguish nested paths, literal keys and an empty selection", () => {
  assert.deepEqual(documentMask([]), { fieldPaths: [] });
  const paths = ["id", "profile.name", "`profile.name`", "_a2.`b\\`c\\\\d`", "`設定`.``"];
  assert.deepEqual(documentMask(paths).fieldPaths.map(p => p.segments), [
    ["id"], ["profile", "name"], ["profile.name"], ["_a2", "b`c\\d"], ["設定", ""],
  ]);
});

test("masks reject malformed paths including lone surrogates", () => {
  for (const path of [
    "", ".a", "a.", "a..b", "0a", "a-b", "名前", "has space", "`open",
    "`bad\\q`", "`end\\", "`a`b", "a`b`", "`\uD800`", "`\uDC00`", null,
  ]) {
    assert.throws(() => documentMask(["id", path]), /field mask path 2/);
  }
  assert.throws(() => documentMask("id"), TypeError);
});

test("mask limits count literal UTF-8 bytes, segments and paths", () => {
  const deep = Array(32).fill("a").join(".");
  const long = "`" + "🌏".repeat(255) + "`.name";
  assert.equal(documentMask([deep, long, ...Array(126).fill("id")]).fieldPaths.length, 128);
  assert.throws(() => documentMask([deep + ".b"]), TypeError);
  assert.throws(() => documentMask([long + "s"]), TypeError);
  assert.throws(() => documentMask(Array(129).fill("a")), TypeError);
});
