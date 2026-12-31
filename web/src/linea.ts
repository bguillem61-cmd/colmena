// La línea de estado de abajo, en pantallas anchas: si la red contesta, cuántos servidores, si hay cola y cómo está la
// moneda. Solo dice lo que han contestado ahora mismo los servidores y la red pública.
import { h, vaciar } from "./dom.ts";
import { icono } from "./iconos.ts";
import { fechaHora, numero, t } from "./idioma.ts";
import { leerSituacion, type Situacion } from "./moneda.ts";
import { quienes } from "./red/contestadores.ts";
import { directorio, type Directorio } from "./red/directorio.ts";
import { leerServidores } from "./red/puertas.ts";

const CADA = 60_000;
const ancha = matchMedia("(min-width: 60rem)");
let reloj = 0;
let visto: { d: Directorio | null; bien: number; total: number; espera: number | null; moneda: Situacion | null } | null = null;

function pintar(): void {
  const caja = document.getElementById("linea")!;
  const l = t.linea;
  if (!visto) return vaciar(caja);
  const { d, bien, total, espera, moneda } = visto;
  const punto = (texto: string) => h("li", null, texto);
  const contacto = d?.red.contestadores.find((c) => c.contacto)?.contacto;
  vaciar(caja, h("ul", { "aria-label": l.titulo },
    h("li", null, h("span", { clase: `vivo ${bien ? "bien" : "mal"}` }, !d ? l.sinRed : bien ? l.conectado : l.sinConexion)),
    d && total > 0 && punto(l.servidores(numero(bien), numero(total))),
    d && bien > 0 && punto(espera === null ? l.sinDatosCola : espera > 0 ? l.cola(espera) : l.sinCola),
    moneda && h("li", null, h("a", { href: "#/moneda" }, t.moneda.estados[moneda.estado].nombre, moneda.estado === "anunciada" && `: ${fechaHora(moneda.fecha * 1000)}`)),
    h("li", { clase: "fin" }, contacto && /^[^\s@]+@[^\s@]+$/.test(contacto)
      ? h("a", { href: `mailto:${contacto}`, clase: "con-icono" }, icono("bandera", "icono pequeno"), " ", l.avisar)
      : h("a", { href: "#/estado" }, t.paginas.estado))));
}

async function vuelta(): Promise<void> {
  clearTimeout(reloj);
  if (ancha.matches && !document.hidden) {
    const d = await directorio();
    const moneda = leerSituacion(d?.red); // no se espera por ella: la red pública puede tardar más que los servidores
    const l = d ? await leerServidores(d) : [];
    const bien = l.flatMap((x) => (x.v ? [x.v] : []));
    // La espera más corta entre los equipos que contestan ahora.
    const esperas = bien.flatMap((v) => (Array.isArray(v.contestadores) ? v.contestadores : [])).filter((c) => c?.en_linea === true).map((c) => Number(c.espera_s ?? 0));
    // En esa cuenta solo salen los de red.json; puede contestar cualquiera que se anuncie.
    const otros = d !== null && !esperas.length && !d.contradice && (await quienes(d)).hay.some((r) => r.enLinea);
    visto = { d, bien: bien.length, total: l.length, espera: esperas.length ? Math.min(...esperas) : otros ? 0 : null, moneda: visto?.moneda ?? null };
    pintar();
    visto.moneda = await moneda;
    pintar();
  }
  reloj = window.setTimeout(() => void vuelta(), CADA);
}

/** Vuelve a escribirla, por ejemplo al cambiar de idioma. */
export const repintarLinea = pintar;

export function empezarLinea(): void {
  void vuelta();
  ancha.addEventListener("change", () => void vuelta());
  document.addEventListener("visibilitychange", () => !document.hidden && void vuelta());
}
