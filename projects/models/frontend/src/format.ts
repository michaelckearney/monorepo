export function bytes(value: number) {
  if (value < 0) return "—";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (value >= 1000 && i < units.length - 1) {
    value /= 1000;
    i++;
  }
  return value.toLocaleString(undefined, { maximumFractionDigits: 1 }) + " " + units[i];
}

export const percent = (n: number) => n < 0 ? "—" : Math.round(n) + "%";
