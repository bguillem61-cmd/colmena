// Programa de escritorio de mentira, SOLO para probar las pantallas locales. Sigue API_LOCAL.md.
// No hay ninguna IA ni ninguna cartera: todo es inventado y nunca sale de las pruebas.
import { randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join, normalize } from "node:path";

const tipos = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".json": "application/json", ".svg": "image/svg+xml", ".png": "image/png", ".webp": "image/webp", ".woff2": "font/woff2", ".webmanifest": "application/manifest+json" };
// La misma política de contenidos que pone el programa de verdad: lo que ella no deja pedir, aquí tampoco sale.
const go = readFileSync(new URL("../../interno/app/servidor.go", import.meta.url), "utf8").match(/^const politica = ((?:.*\n){3})/m)[1];
const politica = [...go.matchAll(/"([^"]*)"/g)].map((x) => x[1]).join("");
const HUECO = '<script id="local" type="application/json">null</script>';

/** Arranca en un puerto libre. red: lo que contesta /v1/red (o null si el programa no trae red). */
export function programa(dist, red = null) {
  const token = randomBytes(32).toString("hex");
  const p = {
    token,
    pedidos: [],
    estado: {
      v: 1, version: "0.1.0", sistema: "linux",
      funciones: ["trabajar", "cartera", "recuperar", "copia", "pagar", "chat", "ajustes", "mejora", "detectar", "comprobar", "responsables", "actualizar", "salir", "ensenar"],
      encendido: false, fase: "parado", motivo: null, detalle: null, desde_ms: Date.now(), sigue_en_s: null, despierto: false, progreso: null,
      modelo: { nombre: "Modelo de prueba E2B", origen: "Creador de prueba", licencia: "Apache 2.0", parche: null, bytes: 2620370912, listo: true },
      equipo: { clase: "cpu-x64", motor: "b13368", fichas_s_mil: 11200, memoria_bytes: 16e9, huecos: 2, huecos_max: 4 },
      hoy: { tareas: 12, repasos: 3, fichas: 40211, segundos: 5400 },
      siempre: { tareas: 140, repasos: 22, fichas: 512000, segundos: 61200 },
      monedas: { simbolo: "", pendientes: "3200000000000000000", recibidas: "0", proximo_pago_ms: null },
      red: red && { perfil: red.perfil.nombre, aviso: "", conectado: true, puerta: red.puertas[0], turno: 5 },
      actualizacion: null, avisos: [],
      ensenar: {
        puede: true, motivo: "Este ordenador puede enseñar con su tarjeta NVIDIA GeForce RTX 4090.", otra: "", con_memoria: false, encendido: false, pausado: false, aviso_aceptado: null, bajado: 0,
        fase: "parado", detalle: "", desde_ms: 0, progreso: null, carrera: null, total: { carreras: 0, dentro: 0, repasos: 0, fichas: 0 }, error: "",
      },
    },
    ajustes: { arranque: false, solo_enchufado: true, pausa_en_uso: true, minutos_libre: 3, despierto: true, huecos: 2, huecos_max: 4, aviso_aceptado: null, usar_monedas: false, mejora: false, no_disponibles: [] },
    cartera: {
      cuenta: `0x${"ab".repeat(20)}`, nodo: `0x${"cd".repeat(20)}`, simbolo: "", saldo: "0", credito: "0", pendientes: "3200000000000000000",
      proximo_pago_ms: null, pagos: [{ epoca: 12, cantidad: "1000000000000000000", estado: "pendiente", ms: Date.now() + 86400e3 }], palabras_apuntadas: false,
      codigo_copia: "BBFK-HH91-MB78-3VTF-2XZW-VV22-3A2Z-ENJS-E3C8-5YYY-19V2-4XGZ-D051-CY89",
    },
    // Las palabras de la cartera de ahora y las de otra, la que se recupera. Con las mismas en otro orden no sale ninguna.
    palabras: "casa mesa luna río pan sol nube flor mar tren gato voz".split(" "),
    otra: { palabras: "voz gato tren mar flor nube sol pan río luna mesa casa".split(" "), cuenta: `0x${"12ef".repeat(10)}` },
    // Lo que sabe el programa de quién contesta: los de red.json y uno de fuera.
    guia: {
      elegido: null, puertas: red?.puertas ?? [],
      responsables: [...new Set((red?.contestadores ?? []).map((c) => c.responsable))].map((nombre) => {
        const suyos = red.contestadores.filter((c) => c.responsable === nombre);
        return { id: nombre, nombre, contacto: suyos[0].contacto, pais: suyos[0].pais, de_red: true, desde_ms: 0, en_linea: true, espera_s: 0, parecido: false, elegido: false, codigo: "",
          equipos: suyos.map(({ nodo, clave_x }) => ({ nodo, clave_x, puertas: red.puertas })) };
      }),
    },
    respuesta: "Hola. Esto lo ha escrito **este ordenador**.\n\n- Uno\n- Dos",
    error: null,
  };
  const srv = createServer(async (q, r) => {
    const ruta = new URL(q.url, "http://x").pathname;
    const da = (n, v) => {
      r.writeHead(n, { "Content-Type": "application/json", "Cache-Control": "no-store" });
      r.end(JSON.stringify(v));
    };
    let cuerpo = "";
    for await (const c of q) cuerpo += c;
    const j = cuerpo ? JSON.parse(cuerpo) : {};
    if (ruta.startsWith("/local/")) {
      p.pedidos.push([q.method, ruta, j]);
      if (q.headers["x-token"] !== token) return da(401, { error: "token", detalle: "Esta página es de otra sesión." });
      const o = `${q.method} ${ruta.slice(7)}`;
      if (o === "GET estado") return da(200, p.estado);
      if (o === "GET ajustes") return da(200, p.ajustes);
      if (o === "GET cartera") return da(200, p.cartera);
      if (o === "POST empezar") {
        if (j.acepta) p.ajustes.aviso_aceptado = j.acepta;
        Object.assign(p.estado, { encendido: true, fase: "trabajando", motivo: "examinando", despierto: true });
        return da(202, { ok: true });
      }
      if (o === "POST parar") {
        Object.assign(p.estado, { encendido: false, fase: "parado", motivo: null, despierto: false });
        return da(202, { ok: true });
      }
      const en = p.estado.ensenar;
      if (o === "POST ensenar/empezar") {
        if (p.noEnsena) return da(409, p.noEnsena);
        if (!j.acepta && !en.aviso_aceptado) return da(409, { error: "aviso", detalle: "Antes de empezar hay que leer y aceptar el aviso." });
        en.aviso_aceptado = j.acepta ?? en.aviso_aceptado;
        Object.assign(en, { encendido: true, pausado: false, error: "", fase: "bajando", bajado: 12e9, progreso: { hechos: 12e9, total: 26.7e9, quedan_s: 720 } });
        Object.assign(p.estado, { encendido: false, fase: "parado", motivo: null, despierto: true });
        return da(202, { ok: true });
      }
      if (o === "POST ensenar/pausar") return Object.assign(en, { pausado: true, fase: "pausado", carrera: null, progreso: null }), da(202, { ok: true });
      if (o === "POST ensenar/seguir") return Object.assign(en, { pausado: false, fase: "preparando" }), da(202, { ok: true });
      if (o === "POST ensenar/parar") return Object.assign(en, { encendido: false, pausado: false, fase: "parando", progreso: null }), da(202, { ok: true });
      if (o === "POST ensenar/borrar") return (en.bajado = 0), da(200, { libres: 31e9 });
      if (o === "POST ensenar/elegir") {
        if (p.tardaElegir) await new Promise((b) => setTimeout(b, p.tardaElegir)); // buscar el fichero de una que no viene en el programa
        const x = en.cuales.find((c) => c.id === j.a);
        if (en.encendido) return da(409, { error: "ensenando", detalle: "Este ordenador está enseñando a la IA y su tarjeta no se comparte. Para primero" });
        if (!x) return da(500, { error: "fallo", detalle: "No encuentro ninguna aspirante que empiece por ahí." });
        return Object.assign(en, { a: x.id, puede: x.puede, motivo: x.motivo }), da(202, { ok: true });
      }
      if (o === "POST aspirantes/presentar") {
        try {
          return da(200, { id: "d".repeat(64), nombre: JSON.parse(j.fichero).nombre });
        } catch {
          return da(400, { error: "aspirante", detalle: "Ese fichero no es el de una aspirante." });
        }
      }
      if (o === "POST ajustes") {
        Object.assign(p.ajustes, j);
        return da(200, p.ajustes);
      }
      if (o === "POST cartera/recargar") {
        if (p.noRecarga) return da(409, p.noRecarga);
        const n = BigInt(j.monedas) * 10n ** 18n;
        Object.assign(p.cartera, { saldo: String(BigInt(p.cartera.saldo) - n), credito: String(BigInt(p.cartera.credito) + n) });
        return da(200, { tx: `0x${"1".repeat(64)}` });
      }
      if (o === "POST cartera/paga") return p.ajustes.usar_monedas ? da(200, { cuenta: p.cartera.cuenta, firma: `0x${"2".repeat(130)}` }) : da(409, { error: "apagado", detalle: "Has elegido no usar tus monedas." });
      if (o === "POST cartera/vale") {
        p.cartera.credito = String(BigInt(p.cartera.credito) - BigInt(j.fichas) * 5n * 10n ** 14n);
        return da(200, { sobre: { t: "vale", c: "", f: "" } });
      }
      if (o === "POST cartera/palabras") return da(200, { palabras: p.palabras });
      if (o === "POST cartera/recuperar") {
        const malas = j.palabras.flatMap((w, i) => (w && !p.palabras.includes(w) ? [i + 1] : []));
        const es = (l) => l.join() === j.palabras.join();
        const cuenta = es(p.otra.palabras) ? p.otra.cuenta : es(p.palabras) ? p.cartera.cuenta : null;
        const abierta = p.estado.funciones.includes("cartera");
        const v = { malas, cuenta, anterior: abierta ? p.cartera.cuenta : "" };
        if (!j.confirmo) return da(200, v);
        if (p.noRecupera) return da(409, p.noRecupera);
        Object.assign(p.cartera, { cuenta, palabras_apuntadas: true, credito: "0", pagos: [] });
        if (!abierta) p.estado.funciones.push("cartera", "trabajar");
        p.estado.avisos = p.estado.avisos.filter((x) => !x.codigo.startsWith("cartera"));
        return da(200, { ...v, apartada: "cartera-apartada-1.json" });
      }
      if (o === "POST copia/probar") {
        if (!j.fichero.includes("paquetes")) return da(400, { error: "copia", detalle: "Ese fichero no es una copia de las llaves, o está estropeado." });
        const malas = j.palabras.flatMap((w, i) => (w && !p.palabras.includes(w) ? [i + 1] : []));
        const es = (l) => l.join() === j.palabras.join();
        const abre = es(p.palabras), otra = es(p.otra.palabras);
        return da(200, { creada: "2026-12-30T15:04:05Z", huella: "0a1b2c3d", entera: true, mia: true, malas, ninguna: j.palabras.length > 0 && !malas.length && !abre && !otra, otra, abre });
      }
      if (o === "POST cartera/apuntadas") {
        p.cartera.palabras_apuntadas = true;
        return da(200, { ok: true });
      }
      if (o === "GET responsables") return da(200, p.guia);
      if (o === "POST responsable") {
        p.guia.elegido = p.guia.responsables.find((r) => r.id === j.id) ?? null;
        return p.guia.elegido ? da(200, p.guia) : da(409, { error: "no_esta", detalle: "Ese responsable ya no contesta en esta red." });
      }
      if (o === "POST detectar") return da(200, { fichas: j.texto.length > 100 ? 412 : 20, p_mil_millonesimas: 130, resultado: j.texto.length > 100 ? "lleva_marca" : "no_sabemos" });
      if (o === "POST comprobar") return da(200, { epoca: 12, coincide: true, recibos: 3120, cuentas: 14, detalle: "He repasado 3120 trabajos de 14 carteras." });
      if (o === "POST chat") {
        if (p.error) return da(409, p.error);
        r.writeHead(200, { "Content-Type": "text/event-stream" });
        const ev = (t, v) => r.write(`event: ${t}\ndata: ${JSON.stringify(v)}\n\n`);
        r.write(": sigo\n\n");
        ev("espera", { segundos: null, motivo: "arrancando" });
        for (const t of p.respuesta.split(/(?<= )/)) {
          ev("trozo", { t });
          await new Promise((s) => setTimeout(s, 15));
        }
        ev("fin", { fin: "eog", modelo: "a".repeat(64), fichas: 20 });
        return r.end();
      }
      return ["POST salir", "POST actualizar", "POST modelo/bajar"].includes(o) ? da(202, { ok: true }) : da(501, { error: "no_disponible", detalle: "No está hecho." });
    }
    if (ruta === "/v1/red") return red ? da(200, { red, ahora_ms: Date.now(), turno: 5, version: "0.1.0" }) : da(404, { error: "sin_red", detalle: "Sin red." });
    if (ruta.startsWith("/v1/")) return da(404, { error: "no_esta", detalle: "No está." });
    try {
      const n = ruta === "/" ? "/index.html" : normalize(ruta);
      let b = readFileSync(join(dist, n));
      if (n === "/index.html") b = Buffer.from(b.toString("utf8").replace(HUECO, `<script id="local" type="application/json">{"token":"${token}"}</script>`));
      r.writeHead(200, { "Content-Type": tipos[extname(n)] ?? "application/octet-stream", "Cache-Control": "no-store", "Cross-Origin-Opener-Policy": "same-origin", "Content-Security-Policy": politica });
      r.end(b);
    } catch {
      da(404, { error: "no_existe", detalle: "No existe." });
    }
  });
  return new Promise((bien) => srv.listen(0, "127.0.0.1", () => bien(Object.assign(p, { url: `http://127.0.0.1:${srv.address().port}`, cerrar: () => (srv.closeAllConnections(), srv.close()) }))));
}
