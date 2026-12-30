// The size of a photo that has to fit a longest side. A smaller one stays as it is.
export function fit(width: number, height: number, longest: number): [width: number, height: number] {
  const factor = Math.min(1, longest / Math.max(width, height));
  return [Math.max(1, Math.round(width * factor)), Math.max(1, Math.round(height * factor))];
}
