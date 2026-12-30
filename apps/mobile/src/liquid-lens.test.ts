import { expect, it } from "vitest";
import { fillLensMap } from "./liquid-lens";

it.each([
  [44, 44],
  [358, 64],
])(
  "bends opposite rims inward without displacing the flat centre of a %i x %i lens",
  (width, height) => {
    const data = new Uint8ClampedArray(width * height * 4);
    fillLensMap({ width, height, data, colorSpace: "srgb" });
    const pixel = (x: number, y: number) =>
      data.slice((y * width + x) * 4, (y * width + x + 1) * 4);
    expect([...pixel(width / 2, height / 2)]).toEqual([128, 128, 0, 255]);
    expect([...pixel(0, 0)]).toEqual([128, 128, 0, 255]);
    expect(pixel(3, height / 2)[0]).toBeGreaterThan(245);
    expect(pixel(width - 4, height / 2)[0]).toBeLessThan(10);
    expect(pixel(width / 2, 3)[1]).toBeGreaterThan(245);
    expect(pixel(width / 2, height - 4)[1]).toBeLessThan(10);
  },
);
