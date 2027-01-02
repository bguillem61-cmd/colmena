// Página «Moneda»: en qué estado está, qué se puede hacer hoy, cuántas hay y cuándo llega el próximo pago. Seria a propósito: el aviso va siempre
// a la vista y nada sube contando. Todo se lee de la red pública; quién las tiene sale de los resúmenes que publican los puestos, y cada saldo, del contrato.
import { h, vaciar } from "../dom.ts";
import { guardar, leer } from "../guardar.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { hora, monedas, numero, t } from "../idioma.ts";
import { local } from "../local.ts";
import { ensayo } from "../momento.ts";
import { gasto, PLAZOS, proxima, type Situacion, situacion } from "../moneda.ts";
import { cabecera, cambia, corta, cuandoCambia, cuandoPaga, dato, deprisa, entre, frases, fuera, lineaDePago, llegaLoDeHoy, plegadoVivo, puntos, rato, sello } from "../piezas.ts";
import { type Cuentas, explorador, leerMoneda, saldos, tenedores } from "../red/cadena.ts";
import { type Directorio, directorio, noHayRed } from "../red/directorio.ts";
import { leerServidores } from "../red/puertas.ts";
import type { Red } from "../red/tipos.ts";
import { alLlegar } from "../vida.ts";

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

/** Cómo se reparten las nuevas: una línea partida a escala y, debajo, cada parte con su cifra, del color de su trozo. */
function reparto(): HTMLElement {
  const m = t.moneda;
  const linea = h("div", { clase: "linea-reparto", role: "img", "aria-label": m.reparto.map(([n], i) => `${n}: ${PARTES[i]} %`).join(". ") }, PARTES.map((p, i) => {
    const e = h("i", { clase: `p${i + 1}` });
    e.style.setProperty("--de-cien", String(p));
    return e;
  }));
  alLlegar(linea, () => linea.classList.add("visto"));
  return h("section", { clase: "panel reparto" },
    h("div", { clase: "cab-panel" }, h("h2", null, m.repartoTitulo), h("p", null, m.repartoNota)), linea,
    h("ul", { clase: "sin-punto" }, m.reparto.map(([n, d], i) => h("li", { clase: `p${i + 1}` }, h("strong", null, PARTES[i]), h("div", null, h("h3", null, n), h("p", null, d))))));
}

function contratos(red: Red): Node[] {
  const m = t.moneda;
  const c = red.contratos;
  const l: [string, string, "token" | "address"][] = [
    [m.nombres.moneda, c.moneda, "token"], [m.nombres.liquidador, c.liquidador, "address"], [m.nombres.caja, c.caja, "address"],
    [m.nombres.boveda, c.boveda, "address"], [m.nombres.fondo, c.fondo, "address"],
  ];
  const ex = explorador(red, "token", c.moneda);
  return [
    h("ul", { clase: "filas contratos" }, l.map(([n, d, tipo]) => {
      const u = explorador(red, tipo, d);
      return h("li", null, h("span", { clase: "crece" }, n), u ? fuera(u, corta(d), "mono") : h("code", { title: d }, corta(d)));
    })),
    ex ? fuera(ex, m.explorador, "boton") : h("p", { clase: "tenue" }, m.sinExplorador)];
}

/** Quién las tiene: la conclusión y lo de dentro. */
async function lista(d: Directorio, k: Cuentas): Promise<[string, Node[]]> {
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
  return [m.tenedoresConclusion(numero(filas.length), porcentaje(filas[0]?.[1] ?? 0n, k.existen)), [
    h("p", null, m.tenedoresNota),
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
      falta ? m.faltan(monedas(falta)) : m.completa, filas.length > ver && ` ${m.otras(numero(filas.length - ver))}`)]];
}

export function paginaMoneda(raiz: HTMLElement): () => void {
  const m = t.moneda;
  const estado = h("p", null, sello(t.cargando));
  // Lo primero y lo más grande: que no valen nada o puede que nunca lo valgan. Debajo, que nadie promete otra cosa.
  const avisa = h("strong", null, m.sinValor);
  const enDos = (x: string) => x.split(/: /).flatMap((y, i, l) => [i > 0 && entre(), h("span", { clase: "frase" }, i < l.length - 1 ? `${y}:` : y)]); // «Red de prueba:» y, debajo, lo demás
  const cartel = h("section", { clase: "panel destaca esq cartel", role: "note" },
    h("div", null, h("div", null, estado, h("p", null, avisa)), dibujo3d("moneda")), h("p", null, icono("aviso"), h("span", null, m.promesas)));
  const caja = (clase: string) => h("section", { clase: `panel ${clase}` });
  const [hoy, cuantas, pago] = [caja("hoy-moneda"), caja("existencias"), caja("pago")];
  const tarda = plegadoVivo("tarda", m.pagos.tarda, { ic: "reloj" });
  const ensenar = plegadoVivo("ensenar", m.ensenarTitulo, { ic: "libro" });
  const quien = plegadoVivo("quien-tiene", m.tenedores, { ic: "ojo" });
  const mirar = plegadoVivo("contratos", m.contratos, { ic: "documento" });
  const siempre = h("ul", { clase: "panel zonas siempre-cierto" }, // estas dos no se pliegan nunca
    !local && h("li", null, icono("llave"), h("p", null, frases(m.nuncaPide))), h("li", null, icono("aviso"), h("p", null, frases(m.contratosSinRevisar))));
  const zonas = h("div", { clase: "por-zonas moneda" }, cartel, hoy, reparto(), cuantas, pago, siempre);
  raiz.append(cabecera(m.titulo, m.entrada), zonas,
    h("div", { clase: "plegados en-dos" }, tarda.nodo, ensenar.nodo, quien.nodo, mirar.nodo));
  ensenar.poner(m.ensenarConclusion, puntos(m.ensenar), h("p", null, m.ritmo));
  quien.poner(t.cargando, h("p", { role: "status" }, t.cargando));
  let sigue = true;
  let red: Red | undefined;
  let dir: Directorio | null = null;

  function pintarEstado(s: Situacion, ultima?: Cuentas["ultima"], leyendo = false): void {
    const e = m.estados[s.estado];
    const p = m.pagos;
    const zona = (ic: string, titulo: string, texto: string) => texto && h("li", null, icono(ic), h("h3", null, titulo), h("p", null, texto));
    const destino = red ? gasto(red, s) : "no_se";
    vaciar(estado, sello(leyendo ? t.cargando : e.nombre));
    // Qué se puede hacer hoy, qué no y cuándo cambia.
    cambia(hoy, h("h2", { clase: red ? "solo-lector" : "" }, red ? m.hoyTitulo : m.noDesplegada), h("ul", { clase: "zonas" }, zona("bien", m.hoySi, e.si), zona("mal", m.hoyNo, leyendo ? t.cargando : e.no), zona("reloj", m.cambia, cuandoCambia(red, s))),
      h("p", { clase: "pie-de-panel" }, destino === "todo" ? m.seDestruye : m.gasto[destino]));
    // Cuándo llegan y por qué se tarda. Sin red todavía no hay fecha: solo los plazos.
    const semana = red && proxima(red, ultima);
    if (red) cambia(pago, h("div", { clase: "cab-panel" }, h("h2", null, semana! > 0 ? p.siguiente : p.primeras), h("p", null, cuandoPaga(red, semana!))), lineaDePago(red, semana!), deprisa(red) && h("p", { clase: "pie-de-panel" }, deprisa(red)));
    tarda.poner(p.tardaConclusion, !red && h("p", null, llegaLoDeHoy(red, 0)),
      h("dl", { clase: "renglones" }, p.plazos.map(([a, b], i) => h("div", null, h("dt", null, `${a}: ${rato(red, PLAZOS[i]!)}`), h("dd", null, b)))),
      puntos([`${p.cuenta} ${p.alPrincipio}`, p.solas, red ? p.retrasos(numero(red.perfil.min_nodos_pago)) : ""].filter(Boolean)));
  }

  /** Las cifras o, mientras llegan, sus huecos: así nada se mueve de sitio. */
  function contar(k?: Cuentas): void {
    const v = (x: bigint | undefined) => (x === undefined ? "…" : monedas(x));
    const [existen, creadas, destruidas] = [v(k?.existen), v(k?.creadas), v(k && k.creadas - k.existen)];
    vaciar(cuantas,
      h("dl", { clase: `existen ${existen.length > 10 ? "larga" : ""}` }, dato(m.existen, existen)),
      k && h("p", { clase: "leida" }, m.leida(hora(Date.now()))),
      h("p", { clase: "del-maximo", role: k ? null : "status" }, k ? m.delMaximo(porcentaje(k.creadas, k.tope)) : t.cargando),
      h("dl", { clase: `tira ${Math.max(creadas.length, destruidas.length) > 8 ? "" : "corta"}` }, dato(m.creadas, creadas), dato(m.destruidas, destruidas), dato(m.maximo, v(k?.tope))));
  }
  contar();
  /** Lo que se dice en su lugar cuando no las hay. */
  const sinCifras = (titulo: string, texto: Node | string) => vaciar(cuantas, h("div", { clase: "cuerpo" }, h("p", { clase: "gran-frase" }, titulo), texto));

  async function leerTodo(): Promise<void> {
    let k: Cuentas;
    try {
      k = await leerMoneda(red!);
    } catch {
      if (!sigue) return;
      pintarEstado(situacion(red, null));
      sinCifras(m.sinCadena, h("button", { type: "button", clase: "boton", onclick: () => (contar(), void leerTodo()) }, icono("nueva"), t.reintentar));
      return quien.poner(t.sinDatos, h("p", null, m.sinCadena));
    }
    if (!sigue) return;
    const s = situacion(red, k.apertura);
    pintarEstado(s, k.ultima);
    contar(k);
    mirar.poner(m.contratosConclusion, contratos(red!), h("p", { clase: "tenue" }, m.leidoDe(k.punto)));
    if (k.existen === 0n) return quien.poner(m.sinTenedores, h("p", null, m.sinTenedores));
    const v = (x: bigint | null) => (x === null ? null : monedas(x));
    const hoyHay = h("dl", { clase: "de-cada-parte" },
      dato(m.cajaTitulo, v(k.caja), m.cajaDetalle),
      dato(m.empresaTitulo, v(k.bloqueadas !== null && !k.fin ? k.bloqueadas - (k.liberables ?? 0n) : k.bloqueadas),
        k.fin ? m.empresaNunca : [m.empresaCada(rato(red, 365)), k.liberables !== null && m.empresaLibres(monedas(k.liberables))].filter(Boolean).join(" ")),
      dato(m.fondoTitulo, v(k.fondo), k.fin ? m.fondoNunca : s.estado === "abierta" ? null : m.fondoCerrado));
    await lista(dir!, k).then(([conclusion, tabla]) => sigue && quien.poner(conclusion, tabla, hoyHay), () => quien.poner(t.sinDatos, h("p", null, m.sinCadena)));
  }

  void directorio().then((d) => {
    if (!sigue) return;
    dir = d;
    red = d?.red.contratos.moneda ? d.red : undefined;
    const s = situacion(red, null);
    // Sin moneda no se enseñan cifras, pagos ni quién las tiene: no hay nada que enseñar.
    for (const x of [cuantas, pago, quien.nodo, mirar.nodo]) x.hidden = !red;
    zonas.classList.toggle("sin-moneda", !red); // y el reparto ocupa también el sitio de «Existen ahora»
    pintarEstado(s, undefined, s.estado === "sin_leer" && !!red?.rpc.length);
    if (!d && !noHayRed()) cambia(hoy, h("h2", null, t.estado.noLlego), h("p", { clase: "cuerpo" }, t.estado.noLlegoNota));
    if (red) mirar.poner(m.contratosConclusion, contratos(red));
    if (!red) return;
    if (!red.rpc.length) return sinCifras(m.sinCadena, ""), quien.poner(t.sinDatos, h("p", null, m.sinCadena));
    const de = ensayo(red);
    if (de) {
      cartel.classList.add("mal");
      vaciar(avisa, enDos(m.sinValorPrueba[de]));
    }
    void leerTodo();
  });
  return () => {
    sigue = false;
  };
}
