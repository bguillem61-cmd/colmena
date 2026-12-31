// Página «Moneda»: en qué estado está, cuándo llegan las que se ganan y cuántas hay. Todo se lee de la red pública. La
// lista de quién las tiene sale de los resúmenes que publican los puestos, y cada saldo, del contrato.
import { h, vaciar } from "../dom.ts";
import { guardar, leer } from "../guardar.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { hora, monedas, numero, t } from "../idioma.ts";
import { local } from "../local.ts";
import { esPrueba, gasto, PLAZOS, proxima, type Situacion, situacion } from "../moneda.ts";
import { cabecera, corta, cuandoCambia, dato, fuera, llegaLoDeHoy, panel, proximoPago, puntos, rato, sello, tresPasos } from "../piezas.ts";
import { type Cuentas, explorador, leerMoneda, saldos, tenedores } from "../red/cadena.ts";
import { type Directorio, directorio } from "../red/directorio.ts";
import { leerServidores } from "../red/puertas.ts";
import type { Red } from "../red/tipos.ts";

const porcentaje = (a: bigint, b: bigint): string => {
  if (b === 0n) return "0\u00a0%";
  const p = Number((a * 1_000_000n) / b) / 10_000;
  const n = p.toLocaleString(t.local, { maximumFractionDigits: p < 1 ? 3 : 1 });
  return p > 0 && p < 0.001 ? `<0${(0.001).toLocaleString(t.local).slice(1)}\u00a0%` : `${n}\u00a0%`;
};

/** Una línea que se llena según a / b. Es adorno: el número va siempre escrito al lado. */
function medidor(a: bigint, b: bigint): Node {
  const i = h("i");
  i.style.width = `${b && a ? Math.max(Number((a * 10_000n) / b) / 100, 0.5) : 0}%`;
  return h("span", { clase: "medidor", "aria-hidden": "true" }, i);
}

const PARTES = [85, 10, 5]; // cada una tiene su color (.p1, .p2, .p3), el mismo en toda la página
const clave = () => h("i", { clase: "clave", "aria-hidden": "true" });

/** ahora: el sitio donde después se pone lo que hay hoy de cada parte. */
function reparto(ahora: HTMLElement[]): Node {
  const m = t.moneda;
  return panel(m.repartoTitulo, { clase: "reparto", justo: true, extra: h("p", { clase: "tenue" }, m.repartoNota) },
    h("div", { clase: "barra", role: "img", "aria-label": m.reparto.map(([n], i) => `${n}: ${PARTES[i]} %`).join(". ") },
      PARTES.map((p, i) => h("span", { clase: `parte p${i + 1}`, title: `${m.reparto[i]![0]}: ${p}\u00a0%` }, p))),
    h("ul", { clase: "zonas leyenda" }, m.reparto.map(([n, d], i) => h("li", { clase: `p${i + 1}` },
      h("div", null, h("h3", null, clave(), `${PARTES[i]} · ${n}`), h("p", null, d)), ahora[i]))),
    h("p", { clase: "remate" }, icono("libro"), m.ensenarNota),
    h("p", { clase: "remate" }, icono("info"), m.ritmo));
}

function contratos(red: Red): Node {
  const m = t.moneda;
  const c = red.contratos;
  const l: [string, string, "token" | "address"][] = [
    [m.nombres.moneda, c.moneda, "token"], [m.nombres.liquidador, c.liquidador, "address"], [m.nombres.caja, c.caja, "address"],
    [m.nombres.boveda, c.boveda, "address"], [m.nombres.fondo, c.fondo, "address"],
  ];
  const ex = explorador(red, "token", c.moneda);
  return panel(m.contratos, { clase: "contratos" },
    h("ul", { clase: "filas" }, l.map(([n, d, tipo]) => {
      const u = explorador(red, tipo, d);
      return h("li", null, h("span", { clase: "crece" }, n), u ? fuera(u, corta(d), "mono") : h("code", { title: d }, corta(d)));
    })),
    ex ? fuera(ex, m.explorador, "boton") : h("p", { clase: "tenue" }, m.sinExplorador));
}

async function lista(d: Directorio, k: Cuentas, caja: HTMLElement): Promise<void> {
  const red = d.red;
  const m = t.moneda;
  const claveLista = `tenedores.${red.contratos.liquidador}`;
  const g = leer<{ hasta: number; cuentas: string[] }>(claveLista);
  const vivas = k.ultima == null || g?.hasta === k.ultima ? [] : (await leerServidores(d)).filter((x) => x.v).map((x) => x.url);
  const x = k.ultima == null ? { hasta: -1, cuentas: [] as string[], faltan: 0 } : await tenedores(red, k.ultima, g, vivas);
  if (k.ultima != null && x.faltan === 0) guardar(claveLista, { hasta: x.hasta, cuentas: x.cuentas.slice(0, 5000) });
  const papel = new Map<string, [nombre: string, parte: number]>([
    [red.contratos.boveda, [m.papeles.boveda, 2]], [red.contratos.fondo, [m.papeles.fondo, 3]], [red.contratos.caja, [m.papeles.caja, 1]],
    ...[k.empresa, ...red.cuentas_empresa].flatMap((c): [string, [string, number]][] => (c ? [[c, [m.papeles.empresa, 2]]] : [])),
  ]);
  const dirs = [...new Set([...papel.keys(), ...x.cuentas])].filter(Boolean);
  const s = await saldos(red, dirs);
  const filas = [...s].filter(([, v]) => v > 0n).sort((a, b) => (b[1] > a[1] ? 1 : b[1] < a[1] ? -1 : 0));
  const suma = filas.reduce((a, [, v]) => a + v, 0n);
  // Entre leer el total y leer los saldos puede haber cambiado algo: un desajuste mínimo se ve y se dice.
  const falta = k.existen > suma ? k.existen - suma : 0n;
  const ver = 100;
  vaciar(caja,
    h("table", { clase: "tenedores" },
      h("thead", null, h("tr", null, h("th", { scope: "col" }, `${m.quien} · ${m.direccion}`), h("th", { scope: "col", clase: "cifra" }, m.saldo), h("th", { scope: "col", clase: "cifra parte" }, m.parte))),
      h("tbody", null, filas.slice(0, ver).map(([d, v]) => {
        const u = explorador(red, "address", d);
        const [nombre, parte] = papel.get(d) ?? [m.papeles.ayuda, 1];
        const quien = [clave(), h("span", null, nombre, h("small", { clase: "mono", title: d }, corta(d)))];
        return h("tr", { clase: `p${parte}` },
          h("th", { scope: "row" }, u ? fuera(u, quien, "quien") : h("span", { clase: "quien" }, quien)),
          h("td", { clase: "cifra" }, monedas(v), h("small", null, porcentaje(v, k.existen))), // en el móvil la parte va debajo
          h("td", { clase: "cifra parte" }, h("div", null, medidor(v, k.existen), porcentaje(v, k.existen))));
      }))),
    h("p", { clase: `remate ${falta ? "mal" : ""}` }, icono(falta ? "aviso" : "bien"),
      falta ? m.faltan(monedas(falta)) : m.completa, filas.length > ver && ` ${m.otras(numero(filas.length - ver))}`));
}

/** Qué se puede hacer hoy, qué no y cuándo cambia. */
const deHoy = (red: Red | undefined, s: Situacion, leyendo: boolean): Node => {
  const m = t.moneda;
  const e = m.estados[s.estado];
  const zona = (ic: string, titulo: string, texto: string) => h("li", null, icono(ic), h("h3", null, titulo), h("p", null, texto));
  return panel(m.hoyTitulo, { justo: true },
    h("ul", { clase: "zonas con-iconos" }, zona("bien", m.hoySi, e.si), zona("mal", m.hoyNo, leyendo ? t.cargando : e.no), zona("reloj", m.cambia, cuandoCambia(red, s))),
    h("p", { clase: "remate" }, icono("moneda"), m.gasto[red ? gasto(red, s) : "no_se"]));
};

/** Cuándo llegan y por qué se tarda. Sin red todavía no hay fecha: solo los plazos. */
const dePagos = (red: Red | undefined, ultima: Cuentas["ultima"]): Node => {
  const p = t.moneda.pagos;
  return panel(red && proxima(red, ultima) > 0 ? p.siguiente : p.primeras, {},
    red ? proximoPago(red, ultima, true) : [h("p", { clase: "llegan" }, icono("reloj"), llegaLoDeHoy(red, 0)), tresPasos(p.plazos.map(([a, b], i) => [a!, 0, rato(red, PLAZOS[i]!), b!]))],
    puntos([`${p.cuenta} ${p.alPrincipio}`, p.solas, red ? p.retrasos(numero(red.perfil.min_nodos_pago)) : ""].filter(Boolean)));
};

export function paginaMoneda(raiz: HTMLElement): () => void {
  const m = t.moneda;
  const estado = h("p", null, sello(t.cargando));
  const avisa = h("strong", null, m.sinValor);
  const cartel = h("div", { clase: "nota con-icono", role: "note" }, icono("aviso"), h("div", null, h("p", null, avisa), h("p", null, m.promesas), !local && h("p", null, h("strong", null, m.nuncaPide)), h("p", null, m.contratosSinRevisar)));
  const cifras = h("div", { clase: "recuento" });
  const hoy = h("div");
  const pagos = h("div");
  const ahora = PARTES.map(() => h("div"));
  const quien = h("div");
  const enQuien = (texto: string) => vaciar(quien, h("p", { clase: "sin-nada", role: "status" }, texto));
  enQuien(t.cargando);
  const abajo = h("div", { clase: "rejilla con-lado" }, panel(m.tenedores, { clase: "quien-tiene", justo: true }, h("p", { clase: "bajo-titulo" }, m.tenedoresNota), quien));
  raiz.append(
    h("section", { clase: "panel destaca esq portada" },
      h("div", { clase: "cuerpo" }, dibujo3d("moneda"), estado, cabecera(m.titulo, m.entrada), cartel), cifras),
    hoy, pagos, reparto(ahora), abajo);
  let sigue = true;
  let red: Red | undefined;
  let dir: Directorio | null = null;

  function pintarEstado(s: Situacion, ultima?: Cuentas["ultima"], leyendo = false): void {
    vaciar(estado, sello(leyendo ? t.cargando : m.estados[s.estado].nombre));
    vaciar(hoy, deHoy(red, s, leyendo));
    vaciar(pagos, dePagos(red, ultima));
  }

  /** Las cifras o, mientras llegan, sus huecos: así nada se mueve de sitio. */
  function contar(k?: Cuentas): void {
    const v = (x: bigint | undefined) => (x === undefined ? "…" : monedas(x));
    vaciar(cifras,
      h("dl", null,
        dato(m.existen, v(k?.existen)), dato(m.creadas, v(k?.creadas)), dato(m.destruidas, v(k && k.creadas - k.existen)), dato(m.maximo, v(k?.tope), m.maximoDetalle)),
      h("div", { clase: "medida" }, medidor(k?.creadas ?? 0n, k?.tope ?? 0n),
        k ? [h("p", null, m.delMaximo(porcentaje(k.creadas, k.tope))), h("p", null, m.leido(hora(Date.now()), k.punto))] : h("p", { role: "status" }, t.cargando)));
  }
  contar();
  /** Lo que se dice en su lugar cuando no las hay. */
  const sinCifras = (titulo: string, texto: Node | string) => vaciar(cifras, h("div", { clase: "sin-recuento" }, h("p", { clase: "frase" }, titulo), texto));

  async function leerTodo(): Promise<void> {
    let k: Cuentas;
    try {
      k = await leerMoneda(red!);
    } catch {
      if (!sigue) return;
      pintarEstado(situacion(red, null));
      sinCifras(m.sinCadena, h("button", { type: "button", clase: "boton", onclick: () => (contar(), void leerTodo()) }, icono("nueva"), t.reintentar));
      return enQuien(t.sinDatos);
    }
    if (!sigue) return;
    const s = situacion(red, k.apertura);
    pintarEstado(s, k.ultima);
    contar(k);
    const v = (x: bigint | null) => (x === null ? null : monedas(x));
    [
      dato(m.cajaTitulo, v(k.caja), m.cajaDetalle),
      dato(m.empresaTitulo, v(k.bloqueadas !== null && !k.fin ? k.bloqueadas - (k.liberables ?? 0n) : k.bloqueadas),
        k.fin ? m.empresaNunca : [m.empresaCada(rato(red, 365)), k.liberables !== null && m.empresaLibres(monedas(k.liberables))].filter(Boolean).join(" ")),
      dato(m.fondoTitulo, v(k.fondo), k.fin ? m.fondoNunca : s.estado === "abierta" ? null : m.fondoCerrado),
    ].forEach((x, i) => vaciar(ahora[i]!, h("dl", null, x)));
    if (k.existen === 0n) return enQuien(m.sinTenedores);
    await lista(dir!, k, quien).catch(() => enQuien(m.sinCadena));
  }

  void directorio().then((d) => {
    if (!sigue) return;
    dir = d;
    red = d?.red.contratos.moneda ? d.red : undefined;
    const s = situacion(red, null);
    pintarEstado(s, undefined, s.estado === "sin_leer");
    if (!red?.rpc.length) {
      sinCifras(m.noDesplegada, h("p", null, m.noDesplegadaTexto));
      return enQuien(m.sinTenedores);
    }
    if (esPrueba(red)) {
      cartel.classList.add("mal");
      avisa.textContent = `${t.prueba}.`;
    }
    abajo.append(contratos(red));
    void leerTodo();
  });
  return () => {
    sigue = false;
  };
}
