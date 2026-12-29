import { describe, expect, it } from "vitest";

import { Hex } from "./misc";

/** What Go's hex.EncodeToString makes of a string: its UTF-8 bytes. */
const goHex = (s: string) =>
  Array.from(new TextEncoder().encode(s), (b) => b.toString(16).padStart(2, "0")).join("");

describe("Hex", () => {
  it("round-trips ASCII in Go's lowercase format", () => {
    expect(Hex.encode('{"a":1}')).toBe(goHex('{"a":1}'));
    expect(Hex.decode(Hex.encode('{"a":1}'))).toBe('{"a":1}');
  });

  // Characterization: Hex works on UTF-16 code units, Go on UTF-8 bytes.
  it("decodes byte by byte, so UTF-8 from Go comes out as mojibake", () => {
    expect(Hex.decode(goHex("Mü"))).toBe("M\u00c3\u00bc");
  });

  it("encodes characters above U+00FF with more than two digits, which decode cannot read back", () => {
    expect(Hex.encode("€")).toBe("20ac");
    expect(Hex.decode(Hex.encode("€"))).not.toBe("€");
  });
});
