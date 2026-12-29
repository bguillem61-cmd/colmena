// Gastar monedas de ensayo para que una pregunta pase antes en la cola. Solo existe dentro del programa:
// la página no ve ninguna clave, pide cada firma al programa (API_LOCAL.md, apartado 6). Aquí no se dibuja nada.
import { type AjustesLocal, type CarteraLocal, type EstadoLocal, local, pedirLocal, verLocal } from "./local.ts";
import type { Pagador } from "./red/preguntar.ts";

export interface Monedas {
  /** El programa sabe pagar en esta red. */
  puede: boolean;
  /** La persona lo ha encendido. De fábrica, apagado. */
  usar: boolean;
  /** Recargado y sin gastar; null si no se sabe. */
  credito: string | null;
  /** Lo que hay en su cuenta; null si no se sabe. */
  saldo: string | null;
}

const nada: Monedas = { puede: false, usar: false, credito: null, saldo: null };
let ultimas: Monedas = nada;

/** Lo último que se sabe, sin esperar. */
export const monedasYa = (): Monedas => ultimas;

/** Pregunta al programa si puede pagar, si está encendido y cuánto hay. En internet siempre dice que no. */
export async function leerMonedas(): Promise<Monedas> {
  if (!local) return nada;
  const e = await verLocal<EstadoLocal>("estado").catch(() => null);
  if (!e?.funciones?.includes("pagar")) return (ultimas = nada);
  const [a, c] = await Promise.all([
    verLocal<AjustesLocal>("ajustes").catch(() => null),
    verLocal<CarteraLocal>("cartera").catch(() => null),
  ]);
  return (ultimas = { puede: true, usar: a?.usar_monedas === true, credito: c?.credito ?? null, saldo: c?.saldo ?? null });
}

/** Enciende o apaga el ajuste. Falla si el programa no lo guarda. */
export async function usarMonedas(si: boolean): Promise<void> {
  const a = await pedirLocal<AjustesLocal>("ajustes", { usar_monedas: si });
  ultimas = { ...ultimas, usar: a.usar_monedas === true };
}

/** Pasa monedas enteras al crédito. Puede tardar lo que tarde la red pública en apuntarlo. */
export const recargar = (monedas: number) => pedirLocal<{ tx: string }>("cartera/recargar", { monedas: String(monedas) }, 250_000);

/** Quien firma los pagos: el programa. */
export const pagador: Pagador = {
  paga: (id, nodo) => pedirLocal<{ cuenta: string; firma: string }>("cartera/paga", { id, nodo }),
  vale: async (id, nodo, fichas) => {
    await pedirLocal("cartera/vale", { id, nodo, fichas }, 30_000);
  },
};
