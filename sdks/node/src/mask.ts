const utf8 = new TextEncoder();

function fieldPath(path: string, index: number): { segments: string[] } {
  const label = `field mask path ${index + 1}`;
  if (typeof path !== "string" || /[\uD800-\uDFFF]/u.test(path)) {
    throw new TypeError(`${label} must be a valid Unicode string`);
  }

  // Match at the current position only. A quoted key can contain literal dots.
  const segment = /[A-Za-z_][A-Za-z_0-9]*|`(?:[^`\\]|\\[`\\])*`/y;
  const segments: string[] = [];
  for (;;) {
    const match = segment.exec(path);
    if (!match) throw new TypeError(`${label} expected a field name`);
    const name = match[0];
    segments.push(name.startsWith("`") ? name.slice(1, -1).replace(/\\([`\\])/g, "$1") : name);
    if (segments.length > 32) throw new TypeError(`${label} exceeds 32 segments`);
    if (segment.lastIndex === path.length) break;
    if (path[segment.lastIndex] !== ".") throw new TypeError(`${label} expected a dot`);
    segment.lastIndex++;
  }
  if (utf8.encode(segments.join("")).length > 1024) {
    throw new TypeError(`${label} exceeds 1024 UTF-8 bytes`);
  }
  return { segments };
}

/** Convert Firestore-style field paths to literal Protobuf segments. */
export function documentMask(paths: readonly string[]): { fieldPaths: { segments: string[] }[] } {
  if (!Array.isArray(paths) || paths.length > 128) {
    throw new TypeError("field mask must be an array of at most 128 paths");
  }
  return { fieldPaths: Array.from(paths, fieldPath) };
}
