// Byte counts as short human text: 999 B, 12.4 KB, 3.10 MB, 1.2 GB.
export function bytesText(n: number) {
  if (n < 1000) return n + " B";
  const u = ["KB", "MB", "GB", "TB"];
  let v = n / 1000,
    i = 0;
  while (v >= 1000 && i < u.length - 1) {
    v /= 1000;
    i++;
  }
  return v.toFixed(v < 10 ? 2 : v < 100 ? 1 : 0) + " " + u[i];
}
