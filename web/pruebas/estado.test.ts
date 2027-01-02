// La página Estado no repite nada que no cuadre: ni un servidor dos veces, ni más puestos ajenos de los que hay.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { ponIdioma } from "../src/idioma.ts";
import { ajenos, averias, conSuReloj, enPalabras, ordenadores, pagosDe, porEnsenar, porLaQueSupero, puestosDe } from "../src/paginas/estado.ts";
import { unicos } from "../src/red/puertas.ts";
import { leerRed } from "../src/red/tipos.ts";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";

const dice = (url: string, dir: string | null, puestos_ajenos?: unknown) => ({ url, ms: dir ? 5 : null, v: dir ? { puerta: { dir }, control: { puestos_ajenos } } : null });

test("un servidor que sale con su nombre y con su número cuenta una vez", () => {
  const l = [dice("https://1-2-3-4.sslip.io", "0xa"), dice("https://b.ejemplo", "0xb"), dice("https://1.2.3.4", "0xa"), dice("https://c.ejemplo", null), dice("https://5.6.7.8", null)];
  assert.deepEqual(unicos(l).map((x) => x.url), ["https://1-2-3-4.sslip.io", "https://b.ejemplo", "https://c.ejemplo", "https://5.6.7.8"]);
  assert.equal(unicos([{ url: "https://x.ejemplo", ms: 1, v: {} }, { url: "https://y.ejemplo", ms: 1, v: {} }]).length, 2, "los que no dicen quiénes son no se juntan");
  // Apagado del todo también es uno, no dos; y si falla solo el nombre, sale la dirección que sí contesta.
  const nombre = dice("https://1-2-3-4.sslip.io", null), numero = dice("https://1.2.3.4", null);
  assert.deepEqual(unicos([nombre, dice("https://b.ejemplo", "0xb"), numero]).map((x) => x.url), ["https://1-2-3-4.sslip.io", "https://b.ejemplo"]);
  assert.deepEqual(unicos([nombre, dice("https://1.2.3.4", "0xa")]).map((x) => [x.url, x.ms]), [["https://1.2.3.4", 5]]);
  assert.equal(unicos([dice("http://127.0.0.1:1", "0xa"), dice("http://127.0.0.1:2", "0xb")]).length, 2, "dos servidores en una misma máquina son dos");
});

test("si en una semana hay más de una carrera con trabajo, se dice cuál, qué puestos las abrieron y la de cuál vale", () => {
  // Con las palabras que escribe el programa: si cambian allí, esto deja de casar y se ve.
  const go = (r: RegExp) => r.exec(readFileSync(fileURLToPath(new URL("../../cmd/red/notas_solas.go", import.meta.url)), "utf8"))![1]!;
  const una = (p: number) => go(/Sprintf\("(la %\.12s…, que abrió el puesto %d)"/).replace("%.12s", "aaaa").replace("%d", String(p));
  const texto = (e: number, ...ps: number[]) => {
    const l = ps.map(una);
    return go(/Sprintf\("(en la semana %d hay %d carreras[^"]+)"/).replace("%d", String(e)).replace("%d", String(ps.length)).replace("%s", l.slice(0, -1).join(", ")).replace("%s", l.at(-1)!).replace("%d", String(ps[0]));
  };
  const min = 60_000, ahora = 1_000 * min;
  const dice = (...i: [number, string][]) => i.map(([ms, t], k) => ({ url: `https://${k}.ejemplo`, ms: 1, v: { incidencias: [{ ms: ms * min, fin_ms: null, texto: t }] } }));
  // Cada servidor se entera a su hora: es la misma.
  const [x, ...mas] = averias(dice([100, texto(12, 9, 3)], [130, texto(12, 9, 3)]), ahora);
  assert.deepEqual([x!.carreras, x!.cuentan, x!.siguen, mas.length], [{ semana: 12, puestos: [3, 9], vale: 9 }, 2, 2, 0]);
  assert.deepEqual(averias(dice([100, texto(7, 4, 4, 1)]), ahora)[0]!.carreras, { semana: 7, puestos: [1, 4], vale: 4 });
  assert.equal(averias(dice([100, texto(12, 3, 9)], [100, texto(13, 3, 9)]), ahora).length, 2);
  assert.equal(averias(dice([100, "en la semana 12 hay 2 carreras con trabajo: escribe tus 12 palabras"]), ahora)[0]!.carreras, null);
  assert.equal(es.estado.averiaCarreras(12, "3", 9, 9, true, true), "En la semana 12 hay más de una carrera con trabajo: las abrieron los puestos 3 y 9. Solo vale una: la del puesto 9. Si no es la buena, tres puestos pueden vetar su nota y seis firmar la de otra.");
  assert.equal(es.estado.averiaCarreras(12, "", 3, 3, false, false), "Según un servidor, en la semana 12 hubo más de una carrera con trabajo: las abrió todas el puesto 3.");
  assert.equal(en.estado.averiaCarreras(12, "1, 3", 9, 9, true, true), "In week 12 more than one race has work in it: seats 1, 3 and 9 opened them. Only one counts: the one from seat 9. If it is not the good one, three seats can veto its mark and six can sign another.");
});

test("en una red de prueba los plazos de siete días se dicen con lo que duran allí", () => {
  const hechos = { a: [{ es: "Con 7 días de aviso.", en: "With 7 days' notice." }], b: "17 días" };
  const con = (dia: number) => ({ perfil: { dia } }) as never;
  ponIdioma("es");
  assert.equal(conSuReloj(hechos, con(86_400)), hechos);
  assert.equal(conSuReloj(hechos, null), hechos);
  assert.deepEqual(conSuReloj(hechos, con(12_342)), { a: [{ es: "Con 24 horas de aviso.", en: "With 24 horas' notice." }], b: "17 días" });
  // Ningún texto fijo de la página dice «7 días» de algo que va con el reloj de la red.
  for (const f of ["es", "en"]) {
    const s = readFileSync(fileURLToPath(new URL(`../src/textos/${f}.ts`, import.meta.url)), "utf8").replace(/^\s*\/\/.*$/gm, "");
    assert.deepEqual(s.match(/[^"`]*\b7 (?:días|days)\b[^"`]*/g) ?? [], [], f);
  }
});

test("puestos de fuera: el número más bajo que digan, y nada si no se entiende", () => {
  assert.equal(ajenos([dice("a", "0xa", 3), dice("b", "0xb", 0)]), 0);
  assert.equal(ajenos([dice("a", "0xa", 3), dice("b", null)]), 3);
  for (const x of [undefined, null, "3", 1000, -1, NaN]) assert.equal(ajenos([dice("a", "0xa", x)]), null);
});

test("cuánto de una semana es por enseñar: solo si la puerta lo dice bien", () => {
  const x = (ensenar: unknown, u: unknown = "13028319770589807291666") => porEnsenar({ epoca: 1, u, ensenar });
  assert.deepEqual(x({ u: "9790871841214807291666", cuentas: 3, fichas: 5823, mejora: 6500 }), { parte: 75.1, carteras: 3, mejora: 6.5 });
  assert.deepEqual(x({ u: "0", cuentas: 1, fichas: 40409 }), { parte: 0, carteras: 1, mejora: null });
  for (const y of [undefined, null, "todo", {}, { u: "1" }, { u: 5, cuentas: 1 }, { u: "-1", cuentas: 1 }, { u: "99999999999999999999999", cuentas: 1 }]) assert.equal(x(y), null);
  for (const u of [null, "", "0", "x", 7]) assert.equal(x({ u: "1", cuentas: 1 }, u), null);
  assert.equal(porEnsenar({ epoca: 1, ensenar: { u: "1", cuentas: 1 } }), null);
  // Lo que cobran quienes enseñaron a otra que la superó va aparte: antes no salía, y se decía que no se había pagado.
  const otra = (aspirante: unknown) => porLaQueSupero({ epoca: 1, u: "1000", ensenar: { u: "0", cuentas: 1, aspirante } });
  assert.deepEqual(otra({ id: "b", u: "400", cuentas: 2, mejora: 900 }), { parte: 40, carteras: 2, mejora: 0.9 });
  for (const y of [undefined, null, 3, { u: "2000", cuentas: 1 }]) assert.equal(otra(y), null);
  assert.equal(porLaQueSupero({ epoca: 1, u: "1000" }), null);
});

const dir = (n: number) => `0x${n.toString(16).padStart(40, "0")}`;
const red = leerRed({ perfil: { dia: 1800, rondas_turno: 200 }, cuentas_empresa: [dir(0xe1), ...Array.from({ length: 9 }, (_, i) => dir(0x901 + i))], puestos: Array.from({ length: 9 }, (_, i) => ({ dir: dir(0x901 + i), url: `https://a${i}.ejemplo` })) });
const cuenta = (puestos: unknown, aviso?: string) => ({ url: "https://x.ejemplo", ms: 5, v: { puestos, control: { aviso } }, cuando: 1 });
const lleno = (cambia: Record<number, object> = {}) => Array.from({ length: 9 }, (_, i) => ({ silla: i, dir: dir(0x901 + i), en_linea: true, empresa: true, desde_ms: 1000, caduca_ms: 2000, callado_desde_ms: 1500, ...cambia[i] }));
const deFuera = { dir: dir(0xf1), empresa: false, merito: true };

test("quién tiene cada puesto: lo dicen las puertas, y sin datos no se dice nada", () => {
  const p = puestosDe(red, [cuenta(lleno({ 4: deFuera }))]);
  assert.deepEqual(p[4], { dir: dir(0xf1), nuestro: false, enLinea: true, desde: 1000, hasta: 2000, callado: 1500, ganado: true });
  assert.deepEqual([p[3]!.nuestro, p[3]!.ganado, p.filter((x) => x.nuestro).length], [true, false, 8]);
  const nada = { dir: "", nuestro: null, enLinea: null, desde: null, hasta: null, callado: null, ganado: false };
  for (const l of [[], [{ url: "https://x.ejemplo", ms: null, v: null, cuando: 1 }], [cuenta(undefined)], [cuenta("nueve")], [cuenta([null, 3, { silla: 0 }, { silla: 0, dir: "Llama al 806" }, { silla: 12, dir: dir(1) }])]]) assert.deepEqual(puestosDe(red, l), Array(9).fill(nada));
  // Una puerta antigua solo dice la dirección: se sabe cuál es por la lista del primer día.
  const vieja = puestosDe(red, [cuenta([{ dir: dir(0x902).toUpperCase().replace("X", "x"), en_linea: false }])]);
  assert.deepEqual([vieja[1], vieja[0]], [{ ...nada, dir: dir(0x902), nuestro: true, enLinea: false }, nada]);
  // Una fecha imposible no se enseña.
  assert.equal(puestosDe(red, [cuenta(lleno({ 0: { caduca_ms: 1e300 } }))])[0]!.hasta, null);
});

test("si las puertas no dicen lo mismo de un puesto, no se presume de que sea de otra persona", () => {
  assert.equal(puestosDe(red, [cuenta(lleno({ 4: deFuera })), cuenta(lleno())])[4]!.nuestro, true);
  assert.equal(puestosDe(red, [cuenta(lleno({ 4: { ...deFuera, dir: dir(0xe1) } }))])[4]!.nuestro, true, "es una cuenta de la empresa, diga lo que diga la puerta");
  // Salvo que una de ellas no pueda leer la red pública: entonces habla de memoria y manda la otra.
  assert.equal(puestosDe(red, [cuenta(lleno({ 4: deFuera })), cuenta(lleno(), "No puedo leer la cadena")])[4]!.nuestro, false);
  // Basta con que una lo vea en línea.
  assert.equal(puestosDe(red, [cuenta(lleno({ 0: { en_linea: false } })), cuenta(lleno())])[0]!.enLinea, true);
});

/** Lo que cuenta cada servidor: uno por hueco, con su propia dirección. */
const cuentan = (...l: unknown[]) => l.map((v, i) => ({ url: `https://s${i}.ejemplo${i}`, ms: v ? 5 : null, v: v as any, cuando: 1 }));
const min = 60_000;
const p3 = (ms: number, fin_ms: number | null) => ({ ms, fin_ms, texto: "El puesto 3 de los que aprueban los pagos no contesta a esta entrada." });
const ven = (...l: unknown[][]) => cuentan(...l.map((incidencias) => ({ incidencias })));

test("la avería que ven varias puertas sale una vez, y sigue abierta si alguna lo dice", () => {
  const una = averias(ven([p3(100 * min, 130 * min)], [p3(101 * min, null)], [p3(102 * min, 131 * min)]));
  assert.deepEqual(una.map((x) => [x.ms / min, x.fin_ms, x.puesto]), [[100, null, 3]]);
  assert.deepEqual(averias(ven([p3(100 * min, 130 * min)], [p3(101 * min, 131 * min)])).map((x) => x.fin_ms! / min), [131]);
  assert.equal(averias(ven([p3(100 * min, 110 * min), p3(200 * min, null), { ms: 100 * min, texto: "Otra cosa" }])).length, 3);
  assert.deepEqual(averias([...ven([null, { texto: "sin hora" }, { ms: -1 }]), ...cuentan(null)]), []);
});

test("de cada avería se sabe cuántos servidores la cuentan: la que se inventa uno solo no llega arriba", () => {
  const l = (...x: unknown[][]) => averias(ven(...x), 300 * min).map((a) => [a.puesto, a.cuentan, a.siguen]);
  assert.deepEqual(l([p3(100 * min, null)], [p3(101 * min, null)], [p3(102 * min, 120 * min)]), [[3, 3, 2]]);
  assert.deepEqual(l([p3(100 * min, null)], [p3(100 * min, 110 * min)], [p3(101 * min, 111 * min)]), [[3, 3, 1]], "dos dicen que acabó: que uno la deje abierta no basta");
  // Varias direcciones de un mismo servidor cuentan una vez.
  const suyas = ["a", "b", "c"].map((n) => ({ url: `https://${n}.mala.example`, ms: 5, v: { incidencias: [p3(100 * min, null)] }, cuando: 1 }));
  assert.deepEqual(averias(suyas, 300 * min).map((a) => [a.cuentan, a.siguen]), [[1, 1]]);
  // Una que empieza en el futuro taparía a la de verdad para siempre: no es una avería.
  const p7 = { ms: 9e12, fin_ms: null, texto: "El puesto 7 no contesta." };
  assert.deepEqual(l([p7, p3(100 * min, null)], [p7, p3(100 * min, null)]), [[3, 2, 2]]);
});

test("quien enseña a la IA también cuenta: antes la página decía cero con seis enseñando", () => {
  const l = cuentan({ ordenadores: { nuestros: 0, otros: 0 }, ensenan: { nuestros: 0, otros: 5, paso: 9 } }, { ordenadores: { nuestros: 1, otros: 2 }, ensenan: { nuestros: 0, otros: 6, paso: 10 } },
    { ordenadores: { nuestros: 1, otros: 2 }, ensenan: { nuestros: 0, otros: 6, paso: 10 } }, null);
  assert.deepEqual(ordenadores(l, "ensenan"), { nuestros: 0, otros: 6 });
  assert.deepEqual(ordenadores(l), { nuestros: 1, otros: 2 });
  assert.deepEqual(ordenadores(l.slice(0, 2), "ensenan"), { nuestros: 0, otros: 5 }, "hasta donde llegan dos: uno solo no la hincha");
  assert.equal(ordenadores(cuentan({ ordenadores: { nuestros: 0, otros: 0 } }, { ensenan: { nuestros: "6", otros: 1 } }), "ensenan"), null, "una puerta anterior, o una que miente, no dice nada");
  assert.equal(ordenadores(cuentan({ ensenan: { nuestros: 0.5, otros: 1 } }, { ensenan: { nuestros: 0.5, otros: 1 } }), "ensenan"), null, "medio ordenador no es una cuenta");
});

const DIA = 86_400;
const EMPIEZA = 1_800_000_000;
const conMoneda = leerRed({ perfil: { nombre: "definitivo", dia: DIA, rondas_turno: 200, min_nodos_pago: 3 }, contratos: { moneda: dir(1), liquidador: dir(2), genesis: EMPIEZA, fin: 0, apertura_maxima: EMPIEZA + 365 * DIA } });
const leida = (ultima: number | null | undefined) => ({ estado: "cerrada" as const, fecha: 0, ultima });
const el = (dia: number) => EMPIEZA + dia * DIA;

test("«¿siguen los pagos?»: solo se dice que sí si en la última semana cerrada cobró alguien", () => {
  const con = (estado: string, cuentas = 10) => [{ epoca: 7, estado: "espera", cuentas: 9 }, { epoca: 6, estado, cuentas }];
  assert.deepEqual(pagosDe(conMoneda, leida(6), con("pagada"), el(90)), { como: "al_dia", semana: 6, carteras: 10 });
  // Una semana sin bastante gente también se cierra, y antes la página decía «Sí» diez semanas seguidas sin que cobrara nadie.
  assert.deepEqual(pagosDe(conMoneda, leida(6), con("sin_informe", 0), el(90)), { como: "nadie", semana: 6 });
  assert.deepEqual(pagosDe(conMoneda, leida(6), con("pagada", 0), el(90)), { como: "cerrada", semana: 6 });
  assert.deepEqual(pagosDe(conMoneda, leida(6), [], el(90)), { como: "cerrada", semana: 6 }, "ningún servidor lo cuenta");
  // Y antes de saberlo no se dice nada.
  assert.deepEqual(pagosDe(conMoneda, null, con("pagada"), el(90)), { como: "cargando" });
  assert.deepEqual(pagosDe(conMoneda, leida(6), null, el(90)), { como: "cargando" });
  assert.deepEqual(pagosDe(conMoneda, leida(undefined), con("pagada"), el(90)), { como: "no_se_sabe" });
  assert.deepEqual(pagosDe(conMoneda, leida(null), [], el(12)), { como: "aun_no" });
  assert.deepEqual(pagosDe(conMoneda, leida(2), con("pagada"), el(90)), { como: "tarde", semana: 3 });
  assert.deepEqual(pagosDe(conMoneda, leida(null), [], el(60)), { como: "tarde", semana: 0 });
  assert.deepEqual(pagosDe(leerRed({ perfil: { dia: DIA, rondas_turno: 200 } }), null, null), { como: "sin_moneda" });
});

test("las semanas: se dice lo mismo que se dibuja, haya las que haya", () => {
  const de = (...l: [number, string][]) => l.map(([epoca, estado]) => ({ epoca, estado })).sort((a, b) => b.epoca - a.epoca);
  const doce = de(...Array.from({ length: 12 }, (_, i): [number, string] => [i + 1, i < 6 ? "pagada" : i < 11 ? (i < 8 ? "ventana" : "espera") : "abierta"]));
  ponIdioma("es");
  // Antes se contaban doce y se dibujaban siete: «2 pagadas» con una sola pintada.
  assert.deepEqual(enPalabras(doce), [["bien", "6, pagada"], ["medio", "7 a 11, comprobándose"], ["ahora", "12, en marcha"]]);
  assert.deepEqual(enPalabras(de([0, "pagada"], [1, "sin_informe"], [2, "pagada"], [3, "pagada"], [4, "abierta"])), [["bien", "0, 2 y 3, pagadas"], ["mal", "1, sin pagar"], ["ahora", "4, en marcha"]]);
  assert.deepEqual(enPalabras(de([0, "abierta"])), [["ahora", "0, en marcha"]]);
  assert.deepEqual(enPalabras([...de([1, "Llama al 806"], [2, "toString"]), { epoca: 3, estado: null }]), [], "un estado que no existe ni se dibuja ni se dice");
  ponIdioma("en");
  assert.deepEqual(enPalabras(doce).map((x) => x[1]), ["6, paid", "7 to 11, being checked", "12, under way"]);
  ponIdioma("es");
});

test("cómo nacerá cada parte se dice de todas, y es lo que dice la guía", () => {
  const lee = (ruta: string) => readFileSync(fileURLToPath(new URL(`../../${ruta}`, import.meta.url)), "utf8");
  const partes: { parte: { es: string }; nace?: { es: string; en: string } }[] = JSON.parse(lee("web/publico/hechos.json")).control;
  assert.deepEqual(partes.filter((c) => !c.nace?.es || !c.nace.en).map((c) => c.parte.es), []);
  const nace = (parte: string) => partes.find((c) => c.parte.es.startsWith(parte))!.nace!.es;
  const guia = lee("docs/quien-controla.md"); // la columna «El primer día»
  for (const [parte, dice, enLaGuia] of [
    ["Los 9 puestos", /nueve personas que no son la empresa\. Salen de un sorteo público/, /\*\*Nueve personas que no son la empresa\.\*\* Salen de un sorteo público/],
    ["La copia de las llaves", /No habrá ninguna\. Cada llave la tendrá solo su dueño/, /No la hay\. Cada llave la tiene solo su dueño/],
    ["El árbitro", /No habrá ninguno/, /no hay ningún árbitro escrito en el programa/],
    ["Qué IA contesta", /La elegirá un examen\. Cualquiera podrá presentar otra/, /\*\*Un examen\.\*\* Cualquiera puede \[proponer otra\]/],
    ["Las versiones nuevas", /La primera la publica quien lanza la red\. Las demás las aprueban 6 de los 9 puestos, con 7 días/, /La primera, quien lanza la red\. Las demás, 6 de los nueve puestos, con 7 días/],
  ] as const) {
    assert.match(nace(parte), dice);
    assert.match(guia, enLaGuia, `la guía ya no dice eso de «${parte}»: cambia también hechos.json`);
  }
});
