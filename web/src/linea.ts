// La línea de estado de abajo, en pantallas anchas: si se puede preguntar, cuántos servidores contestan, si hay cola y cómo está la moneda.
// Si se puede preguntar lo dice momento.ts, como en la portada y en «Estado»: aquí no se echa otra cuenta.
import { h, vaciar } from "./dom.ts";
import { icono } from "./iconos.ts";
import { fechaHora, numero, t } from "./idioma.ts";
import { juzgar, type Momento, type Puede } from "./momento.ts";
import { leerSituacion, type Situacion } from "./moneda.ts";
import { quienes } from "./red/contestadores.ts";
import { directorio } from "./red/directorio.ts";
import { leerServidores } from "./red/puertas.ts";

const CADA = 60_000;
const ancha = matchMedia("(min-width: 60rem)");
let reloj = 0;
let visto: { m: Momento; bien: number; total: number; espera: number; moneda: Situacion | null } | null = null;

/** En rojo, solo lo que falla. Que la red no esté abierta todavía, o que ahora no conteste nadie, no es un fallo. */
function primera(puede: Puede): [tono: string, texto: string] {
  const l = t.linea;
  switch (puede) {
    case "sin_conexion": return ["mal", l.sinInternet];
    case "sin_abrir": return ["", l.sinRed];
    case "no_coincide": return ["mal", l.otraDireccion];
    case "sin_servidores": return ["mal", l.sinConexion];
    default: return ["bien", l.conectado];
  }
}

function pintar(): void {
  const caja = document.getElementById("linea")!;
  const l = t.linea;
  if (!visto) return vaciar(caja);
  const { m, bien, total, espera, moneda } = visto;
  const [tono, texto] = primera(m.puede);
  const hay = m.puede === "nadie" ? l.nadie : m.puede === "elegir" || m.puede === "lista" ? (espera > 0 ? l.cola(espera) : l.contestan(m.contestan)) : "";
  const contacto = m.d?.red.contestadores.find((c) => c.contacto)?.contacto;
  vaciar(caja, h("ul", { "aria-label": l.titulo },
    h("li", null, h("span", { clase: `vivo ${tono}`.trim() }, texto)),
    total > 0 && h("li", null, l.servidores(numero(bien), numero(total))),
    hay && h("li", null, hay),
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
    const [l, lista] = await Promise.all([d ? leerServidores(d) : [], d && !d.contradice ? quienes(d) : null]);
    const bien = l.flatMap((x) => (x.v ? [x.v] : []));
    // La espera más corta entre los equipos que contestan ahora. La cuentan los servidores solo de los que trae la red: de los demás no se sabe.
    const esperas = bien.flatMap((v) => (Array.isArray(v.contestadores) ? v.contestadores : [])).filter((c) => c?.en_linea === true).map((c) => Number(c.espera_s ?? 0));
    visto = { m: juzgar(d, lista), bien: bien.length, total: l.length, espera: esperas.length ? Math.min(...esperas) : 0, moneda: visto?.moneda ?? null };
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
