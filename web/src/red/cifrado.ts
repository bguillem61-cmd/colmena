// La pregunta viaja cerrada desde este dispositivo hasta el equipo que contesta. Las puertas
// intermedias no pueden leerla. Es la misma cuenta que interno/cifrado/cifrado.go:
// HPKE (RFC 9180) base, DHKEM(X25519, HKDF-SHA256), HKDF-SHA256, AES-256-GCM.
import { Aes256Gcm, CipherSuite, HkdfSha256 } from "@hpke/core";
import { DhkemX25519HkdfSha256 } from "@hpke/dhkem-x25519";
import { type Bytes, deB64, deTexto } from "./bytes.ts";

const infoPregunta = "rv1/pregunta|";
const infoRespuesta = "rv1/respuesta|";
const LARGO_CLAVES = 44; // 32 de clave y 12 de número base

const juego = new CipherSuite({
  kem: new DhkemX25519HkdfSha256(),
  kdf: new HkdfSha256(),
  aead: new Aes256Gcm(),
});

/** Saca de la conversación cifrada las claves de una respuesta. */
export type Exportador = (contexto: string) => Promise<Bytes>;

/** Sin una dirección segura (https o este mismo ordenador) el navegador no deja cifrar. */
export function sePuedeCifrar(): boolean {
  return typeof crypto === "object" && typeof crypto.subtle === "object";
}

/** Cifra la pregunta para la clave X25519 (base64url) de un equipo. */
export async function cerrar(
  claveX: string,
  id: string,
  texto: Bytes,
): Promise<{ enc: Bytes; ct: Bytes; exportar: Exportador }> {
  const pub = deB64(claveX);
  if (pub.length !== 32) throw new Error("clave del equipo con longitud incorrecta");
  const c = await juego.createSenderContext({
    recipientPublicKey: await juego.kem.deserializePublicKey(pub.buffer),
    info: deTexto(infoPregunta + id).buffer,
  });
  const ct = await c.seal(texto.buffer, deTexto(id).buffer);
  return {
    enc: new Uint8Array(c.enc),
    ct: new Uint8Array(ct),
    exportar: async (contexto) => new Uint8Array(await c.export(deTexto(contexto).buffer, LARGO_CLAVES)),
  };
}

/** Descifra una pregunta. La web no lo usa: está para comprobar que las dos partes coinciden. */
export async function abrir(
  privada: Bytes,
  id: string,
  enc: Bytes,
  ct: Bytes,
): Promise<{ texto: Bytes; exportar: Exportador }> {
  const c = await juego.createRecipientContext({
    recipientKey: await juego.kem.deserializePrivateKey(privada.buffer),
    enc: enc.buffer,
    info: deTexto(infoPregunta + id).buffer,
  });
  const texto = new Uint8Array(await c.open(ct.buffer, deTexto(id).buffer));
  return {
    texto,
    exportar: async (contexto) => new Uint8Array(await c.export(deTexto(contexto).buffer, LARGO_CLAVES)),
  };
}

/** Descifra (o cifra) los trozos numerados de una respuesta. Cada ejecución del equipo usa su sal. */
export class Flujo {
  private readonly clave: CryptoKey;
  private readonly base: Bytes;
  private readonly id: string;
  private num = 0;
  private acabado = false;

  private constructor(clave: CryptoKey, base: Bytes, id: string) {
    this.clave = clave;
    this.base = base;
    this.id = id;
  }

  static async nuevo(exportar: Exportador, id: string, sal: string): Promise<Flujo> {
    if (!/^[0-9a-f]{32}$/.test(sal)) throw new Error("sal con longitud incorrecta");
    const m = await exportar(infoRespuesta + sal);
    const clave = await crypto.subtle.importKey("raw", m.slice(0, 32), "AES-GCM", false, ["encrypt", "decrypt"]);
    return new Flujo(clave, m.slice(32, LARGO_CLAVES), id);
  }

  /** Número del próximo trozo. */
  get siguiente(): number {
    return this.num;
  }

  get terminado(): boolean {
    return this.acabado;
  }

  private parametros(ultimo: boolean): AesGcmParams {
    const n = this.base.slice();
    const v = new DataView(n.buffer);
    // XOR del contador (64 bits, el byte alto primero) con los bytes 4..11.
    v.setUint32(4, (v.getUint32(4) ^ Math.floor(this.num / 2 ** 32)) >>> 0);
    v.setUint32(8, (v.getUint32(8) ^ (this.num >>> 0)) >>> 0);
    return { name: "AES-GCM", iv: n, additionalData: deTexto(`${this.id}|${this.num}|${ultimo}`), tagLength: 128 };
  }

  async abrir(ct: Bytes, ultimo: boolean): Promise<Bytes> {
    if (this.acabado) throw new Error("la respuesta ya había terminado");
    const t = await crypto.subtle.decrypt(this.parametros(ultimo), this.clave, ct);
    this.num++;
    this.acabado = ultimo;
    return new Uint8Array(t);
  }

  async cerrar(trozo: Bytes, ultimo: boolean): Promise<Bytes> {
    if (this.acabado) throw new Error("la respuesta ya había terminado");
    const c = await crypto.subtle.encrypt(this.parametros(ultimo), this.clave, trozo);
    this.num++;
    this.acabado = ultimo;
    return new Uint8Array(c);
  }
}

export async function nuevaClaveDePrueba(): Promise<{ publica: Bytes; privada: Bytes }> {
  const k = await juego.kem.generateKeyPair();
  return {
    publica: new Uint8Array(await juego.kem.serializePublicKey(k.publicKey)),
    privada: new Uint8Array(await juego.kem.serializePrivateKey(k.privateKey)),
  };
}
