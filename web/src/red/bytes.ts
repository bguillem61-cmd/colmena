// Conversiones pequeñas entre bytes y texto. Sin dependencias.

export type Bytes = Uint8Array<ArrayBuffer>;

const letras = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
const valores = new Map([...letras].map((c, i) => [c, i]));

/** Base64url sin relleno, como base64.RawURLEncoding de Go. */
export function aB64(b: Uint8Array): string {
  let s = "";
  for (let i = 0; i < b.length; i += 3) {
    const n = (b[i]! << 16) | ((b[i + 1] ?? 0) << 8) | (b[i + 2] ?? 0);
    s += letras[n >> 18]! + letras[(n >> 12) & 63]!;
    if (i + 1 < b.length) s += letras[(n >> 6) & 63]!;
    if (i + 2 < b.length) s += letras[n & 63]!;
  }
  return s;
}

/** Lee base64url sin relleno. Falla si hay letras raras o bits que sobran, igual que en Go. */
export function deB64(s: string): Bytes {
  if (s.length % 4 === 1) throw new Error("base64url con longitud incorrecta");
  const b = new Uint8Array(Math.floor((s.length * 3) / 4));
  let acum = 0;
  let bits = 0;
  let k = 0;
  for (const c of s) {
    const v = valores.get(c);
    if (v === undefined) throw new Error("base64url con letras no válidas");
    acum = ((acum << 6) | v) & 0xffff;
    bits += 6;
    if (bits >= 8) {
      bits -= 8;
      b[k++] = (acum >> bits) & 0xff;
    }
  }
  if ((acum & ((1 << bits) - 1)) !== 0) throw new Error("base64url con bits que sobran");
  return b;
}

export function aHex(b: Uint8Array): string {
  let s = "";
  for (const x of b) s += x.toString(16).padStart(2, "0");
  return s;
}

export function aTexto(b: Uint8Array): string {
  return new TextDecoder("utf-8", { fatal: true }).decode(b);
}

export function deTexto(s: string): Bytes {
  return new TextEncoder().encode(s) as Bytes;
}

export function alAzar(n: number): Bytes {
  const b = new Uint8Array(n);
  crypto.getRandomValues(b);
  return b;
}

export async function sha256Hex(b: Bytes): Promise<string> {
  return aHex(new Uint8Array(await crypto.subtle.digest("SHA-256", b)));
}
