// Lectura de los contratos desde el navegador, sin cartera y sin claves: solo preguntas.
import { callada, json, laPrimera, leerCuerpo, limite } from "./pedir.ts";
import { direccionBuena, type Red } from "./tipos.ts";

/** Cuatro primeros bytes de keccak256 de cada función. pruebas/cadena.test.ts los vuelve a calcular. */
export const SELECTOR = {
  "CAP()": "ec81b483",
  "acunado()": "8b107ac1",
  "totalSupply()": "18160ddd",
  "FIN()": "4eac9d86",
  "apertura()": "ce184b21",
  "balanceOf(address)": "70a08231",
  "liberable()": "540376c3",
  "EMPRESA()": "b8b79ad5",
  "ultimaFinalizada()": "d8fb9c8c",
} as const;

export interface Llamada {
  a: string;
  f: keyof typeof SELECTOR;
  dir?: string;
}

const datos = (l: Llamada) => `0x${SELECTOR[l.f]}${l.dir ? l.dir.slice(2).toLowerCase().padStart(64, "0") : ""}`;

interface Dicho {
  r: (bigint[] | null)[];
  punto: string;
  i: number;
}

/**
 * Hace varias llamadas a la vez. Cada resultado son palabras de 32 bytes, o null si el contrato no
 * contestó a esa. Falla si ningún punto de acceso responde o si es de otra cadena. Si uno tarda, se prueba también con el siguiente.
 */
export async function llamar(red: Red, ls: Llamada[], desde = 0): Promise<Dicho> {
  let ultimo: unknown = new Error("sin puntos de acceso");
  const orden = red.rpc.map((_, k) => red.rpc[(desde + k) % red.rpc.length]!);
  const x = await laPrimera(orden, (u) => preguntarA(red, u, ls).catch((e) => {
    ultimo = e;
    return null;
  }), 2000);
  if (!x) throw ultimo;
  return x;
}

async function preguntarA(red: Red, u: string, ls: Llamada[]): Promise<Dicho> {
  const lote = [
    { jsonrpc: "2.0", id: 0, method: "eth_chainId", params: [] as unknown[] },
    ...ls.map((l, n) => ({ jsonrpc: "2.0", id: n + 1, method: "eth_call", params: [{ to: l.a, data: datos(l) }, "latest"] })),
  ];
  const v: any = await json(u, callada(u) ? 4000 : 9000, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(lote) });
  if (!Array.isArray(v) || v.length !== lote.length) throw new Error("respuesta incompleta");
  const por = new Map<number, any>(v.map((x: any) => [Number(x?.id), x]));
  if (Number(texto(por.get(0)?.result)) !== red.cadena_id) throw new Error("es otra cadena");
  const r = ls.map((_, n) => {
    const h = texto(por.get(n + 1)?.result);
    return /^0x([0-9a-fA-F]{64})+$/.test(h) ? h.slice(2).match(/.{64}/g)!.map((w) => BigInt(`0x${w}`)) : null;
  });
  // Si no contestó ninguna, no es que valgan cero: es que no hay contrato o el punto falla.
  if (r.every((x) => x === null)) throw new Error("no contesta ningún contrato");
  return { r, punto: new URL(u).host, i: red.rpc.indexOf(u) };
}

const texto = (x: unknown): string => (typeof x === "string" ? x : "");

const direccion = (w: bigint) => `0x${w.toString(16).padStart(40, "0")}`;

export interface Cuentas {
  tope: bigint;
  creadas: bigint;
  existen: bigint;
  fin: number;
  apertura: number | null; // desde cuándo se puede enviar entre personas; null si no contesta
  empresa: string | null;
  bloqueadas: bigint | null;
  liberables: bigint | null;
  fondo: bigint | null;
  caja: bigint | null;
  ultima: number | null | undefined; // última semana pagada; null si aún no hay ninguna y undefined si no contesta
  punto: string;
}

export async function leerMoneda(red: Red): Promise<Cuentas> {
  const c = red.contratos;
  const { r, punto } = await llamar(red, [
    { a: c.moneda, f: "CAP()" },
    { a: c.moneda, f: "acunado()" },
    { a: c.moneda, f: "totalSupply()" },
    { a: c.moneda, f: "FIN()" },
    { a: c.liquidador, f: "EMPRESA()" },
    { a: c.moneda, f: "balanceOf(address)", dir: c.boveda },
    { a: c.boveda, f: "liberable()" },
    { a: c.moneda, f: "balanceOf(address)", dir: c.fondo },
    { a: c.moneda, f: "balanceOf(address)", dir: c.caja },
    { a: c.liquidador, f: "ultimaFinalizada()" },
    { a: c.moneda, f: "apertura()" },
  ]);
  const n = (i: number) => r[i]?.[0] ?? null;
  const [tope, creadas, existen] = [n(0), n(1), n(2)];
  if (tope === null || creadas === null || existen === null) throw new Error("la moneda no contesta");
  return {
    tope, creadas, existen,
    fin: Number(n(3) ?? BigInt(c.fin)),
    apertura: n(10) === null ? null : Number(n(10)),
    empresa: n(4) === null ? null : direccion(n(4)!),
    bloqueadas: n(5), liberables: n(6), fondo: n(7), caja: n(8),
    ultima: ultimaDe(r[9]),
    punto,
  };
}

/** Una semana que no puede ser (serían más de mil años) es que no se sabe. */
const ultimaDe = (r: bigint[] | null | undefined): number | null | undefined => (!r || (r[1] ?? 0n) > 100_000n ? undefined : r[0] ? Number(r[1] ?? 0n) : null);

/** Solo lo que hace falta para saber en qué estado está la moneda y cuándo es el próximo pago. */
export async function leerApertura(red: Red): Promise<Pick<Cuentas, "apertura" | "ultima">> {
  const { r } = await llamar(red, [{ a: red.contratos.moneda, f: "apertura()" }, { a: red.contratos.liquidador, f: "ultimaFinalizada()" }]);
  return { apertura: r[0] ? Number(r[0][0]) : null, ultima: ultimaDe(r[1]) };
}

export async function saldos(red: Red, dirs: string[]): Promise<Map<string, bigint>> {
  const m = new Map<string, bigint>();
  let i = 0;
  for (let k = 0; k < dirs.length; k += 40) {
    const trozo = dirs.slice(k, k + 40);
    const x = await llamar(red, trozo.map((dir) => ({ a: red.contratos.moneda, f: "balanceOf(address)" as const, dir })), i);
    i = x.i;
    trozo.forEach((d, n) => {
      const v = x.r[n]?.[0];
      if (v !== undefined) m.set(d, v);
    });
  }
  return m;
}

/** Cuentas con pago en el resumen público de un periodo (líneas «p <cuenta> <puntos> <nuevas> <uso>»). */
export function cuentasDe(resumen: string): string[] {
  return [...resumen.matchAll(/^p (0x[0-9a-f]{40}) \d+ \d+ \d+$/gm)].map((m) => m[1]!);
}

/** Dónde contesta hoy cada puesto: cambian de manos, y su dirección la dicen las puertas. Detrás, los del primer día. */
async function sitios(red: Red, puertas: string[]): Promise<string[]> {
  const l = await Promise.all(puertas.slice(0, 9).map((p) => json(`${p}/v1/sillas`, 5000).catch(() => null)));
  const hoy = l.flatMap((v) => (Array.isArray(v?.sillas) ? v.sillas.slice(0, 9) : [])).map((x: any) => direccionBuena(x?.url));
  return [...new Set([...hoy.filter((u): u is string => u !== null), ...red.puestos.map((p) => p.url)])];
}

/** Direcciones que han recibido monedas, según los resúmenes que publican los puestos. puertas: las que contestan, que saben dónde están. */
export async function tenedores(
  red: Red,
  ultima: number,
  guardado: { hasta: number; cuentas: string[] } | null,
  puertas = red.puertas,
  maximo = 300,
): Promise<{ hasta: number; cuentas: string[]; faltan: number }> {
  const cuentas = new Set(guardado?.cuentas ?? []);
  const primera = Math.max(guardado ? guardado.hasta + 1 : 0, ultima - maximo + 1, 0);
  const cola: number[] = [];
  for (let e = ultima; e >= primera; e--) cola.push(e);
  let faltan = guardado ? 0 : Math.max(0, ultima - maximo + 1);
  const puestos = cola.length ? await sitios(red, puertas) : [];
  const callados = new Set<string>(); // al que no contesta no se le vuelve a preguntar
  const uno = async () => {
    for (let e = cola.shift(); e !== undefined; e = cola.shift()) {
      let visto = false;
      let noHay = 0;
      for (let k = 0; k < puestos.length && !visto && noHay < 3; k++) {
        const u = puestos[(e + k) % puestos.length]!;
        if (callados.has(u)) continue;
        const l = limite(6000);
        try {
          const r = await fetch(`${u}/v1/epocas/${e}/resumen`, { credentials: "omit", signal: l.signal });
          l.otraVez(20_000); // ya contesta: el resumen puede ser largo
          if (r.status === 404) noHay++; // tres puestos dicen que ese periodo no tuvo pagos
          if (!r.ok) continue;
          for (const d of cuentasDe(new TextDecoder().decode(await leerCuerpo(r, 32 * 1024 * 1024)))) cuentas.add(d);
          visto = true;
        } catch {
          callados.add(u); // se pregunta a otro
        } finally {
          l.soltar();
        }
      }
      if (!visto && noHay < 3) faltan++;
    }
  };
  await Promise.all([uno(), uno(), uno(), uno()]);
  return { hasta: faltan ? (guardado?.hasta ?? -1) : ultima, cuentas: [...cuentas], faltan };
}

/** Explorador público de la cadena, si lo tiene. En una simulación local no hay nada que ver allí. */
export function explorador(red: Red, tipo: "token" | "address", dir: string): string | null {
  return red.cadena_id === 42161 && red.perfil.nombre !== "local" ? `https://arbiscan.io/${tipo}/${dir}` : null;
}
