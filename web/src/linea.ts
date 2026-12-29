// La línea de estado de abajo, en pantallas anchas: si la red contesta, cuántos servidores, si hay cola y qué
// moneda es. Solo dice lo que han contestado los servidores ahora mismo.
import { h, vaciar } from "./dom.ts";
import { icono } from "./iconos.ts";
import { numero, t } from "./idioma.ts";
import { directorio, type Directorio } from "./red/directorio.ts";
import { json } from "./red/pedir.ts";

const CADA = 60_000;
const ancha = matchMedia("(min-width: 60rem)");
let reloj = 0;
let visto: { d: Directorio | null; bien: number; espera: number | null } | null = null;

function pintar(): void {
  const caja = document.getElementById("linea")!;
  const l = t.linea;
  if (!visto) return vaciar(caja);
  const { d, bien, espera } = visto;
  const punto = (texto: string, clase = "") => h("li", { clase }, texto);
  const total = d?.red.puertas.length ?? 0;
  const contacto = d?.red.contestadores.find((c) => c.contacto)?.contacto;
  vaciar(caja, h("ul", { "aria-label": l.titulo },
    h("li", null, h("span", { clase: `vivo ${bien ? "bien" : "mal"}` }, !d ? l.sinRed : bien ? l.conectado : l.sinConexion)),
    d && total > 0 && punto(l.servidores(numero(bien), numero(total))),
    d && bien > 0 && punto(espera === null ? l.sinDatosCola : espera > 0 ? l.cola(espera) : l.sinCola),
    d && punto(!d.red.contratos.moneda ? l.sinMoneda : d.red.contratos.fin ? l.ensayo : l.moneda),
    h("li", { clase: "fin" }, contacto && /^[^\s@]+@[^\s@]+$/.test(contacto)
      ? h("a", { href: `mailto:${contacto}`, clase: "con-icono" }, icono("bandera", "icono pequeno"), " ", l.avisar)
      : h("a", { href: "#/estado" }, t.paginas.estado))));
}

async function vuelta(): Promise<void> {
  clearTimeout(reloj);
  if (ancha.matches && !document.hidden) {
    const d = await directorio();
    const l = d ? await Promise.all(d.red.puertas.slice(0, 9).map((p) => json(`${p}/v1/estado`, 6000).catch(() => null))) : [];
    const bien = l.filter(Boolean) as any[];
    // La espera más corta entre los equipos que contestan ahora.
    const esperas = bien.flatMap((v) => (Array.isArray(v.contestadores) ? v.contestadores : [])).filter((c) => c?.en_linea === true).map((c) => Number(c.espera_s ?? 0));
    visto = { d, bien: bien.length, espera: esperas.length ? Math.min(...esperas) : null };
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
