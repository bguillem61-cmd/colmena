// Página «Ayudar»: qué hace el programa, qué cuesta, qué hace falta y la descarga.
import { h, ponTexto, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { fechaIso, tamano, t } from "../idioma.ts";
import { modeloDeHoy, modeloNormal, pide } from "../modelo.ts";
import { leerSituacion, semanaDe } from "../moneda.ts";
import { cabecera, cargando, fuera, llegaLoDeHoy, orden, panel, seEnvia, sello } from "../piezas.ts";
import { directorio } from "../red/directorio.ts";
import { json } from "../red/pedir.ts";
import type { Modelo } from "../red/tipos.ts";

type Sistema = "windows" | "mac" | "linux";

interface Archivo {
  sistema: Sistema;
  arquitectura: string;
  tipo: "instalador" | "zip" | "deb" | "tar";
  nombre: string;
  url: string;
  bytes: number;
  sha256: string;
  firmado: boolean;
}

interface Descargas {
  version: string;
  fecha: string;
  codigo: string | null;
  /** La han aprobado los nueve puestos: la lista la hace la puerta que enseña la página, y los ficheros los da ella. */
  aprobada: boolean;
  archivos: Archivo[];
}

const urlBuena = (u: unknown): string | null => {
  try {
    const x = new URL(String(u), document.baseURI);
    return x.protocol === "https:" || x.origin === location.origin ? x.href : null;
  } catch {
    return null;
  }
};

/** Solo pasa lo que está completo: sin dirección o sin un SHA-256 entero, no se enseña. */
export function leerDescargas(v: any): Descargas {
  const l: any[] = Array.isArray(v?.archivos) ? v.archivos : [];
  return {
    version: typeof v?.version === "string" ? v.version : "",
    fecha: typeof v?.fecha === "string" ? v.fecha : "",
    codigo: v?.codigo ? urlBuena(v.codigo) : null,
    aprobada: Array.isArray(v?.aprueban) && v.aprueban.includes("puestos"),
    archivos: l.flatMap((a) => {
      const url = a?.url ? urlBuena(a.url) : null;
      if (!url || !["windows", "mac", "linux"].includes(a.sistema) || !/^[0-9a-f]{64}$/.test(a.sha256)) return [];
      return [{
        sistema: a.sistema, arquitectura: String(a.arquitectura ?? ""), nombre: String(a.nombre ?? url.split("/").pop()), url,
        tipo: ["instalador", "zip", "deb", "tar"].includes(a.tipo) ? a.tipo : "zip",
        bytes: Number(a.bytes) || 0, sha256: a.sha256, firmado: a.firmado === true,
      } as Archivo];
    }),
  };
}

function miSistema(): Sistema | null {
  const u = `${(navigator as any).userAgentData?.platform ?? ""} ${navigator.userAgent}`;
  if (/android|iphone|ipad|mobile/i.test(u)) return null;
  return /windows/i.test(u) ? "windows" : /mac/i.test(u) ? "mac" : /linux|x11/i.test(u) ? "linux" : null;
}

const ordenSha: Record<Sistema, (n: string) => string> = {
  windows: (n) => `Get-FileHash .\\${n}`,
  mac: (n) => `shasum -a 256 ${n}`,
  linux: (n) => `sha256sum ${n}`,
};

/** El primero que conviene de cada sistema; los demás también se enseñan, más abajo. */
const ORDEN = ["instalador", "deb", "zip", "tar"];
const deSistema = (d: Descargas, s: Sistema) => d.archivos.filter((x) => x.sistema === s).sort((x, y) => ORDEN.indexOf(x.tipo) - ORDEN.indexOf(y.tipo));
const junto = (x: string) => x.replace(/ /g, "\u00a0"); // para que una cifra no se separe de lo que mide
const detalle = (x: Archivo) => [t.ayudar.tipos[x.tipo], x.arquitectura, x.bytes ? tamano(x.bytes) : ""].filter(Boolean).map(junto).join(" · ");
const baja = (x: Archivo, texto: string, clase: string) => h("a", { clase: `boton ${clase}`, href: x.url, download: x.nombre }, icono("bajar"), h("span", null, texto));

/** Un sistema: cómo se abre y sus ficheros, con el código para comprobarlos. */
function bloque(s: Sistema, l: Archivo[], mio: boolean): HTMLElement {
  const a = t.ayudar;
  const deb = l.find((x) => x.tipo === "deb");
  return h("details", { clase: "descarga", id: `para-${s}`, open: mio },
    h("summary", null, h("h3", null, a.sistemas[s], mio && h("span", { clase: "etiqueta" }, a.tuyo)), h("small", null, detalle(l[0]!))),
    h("div", { clase: "dos" },
      h("div", null,
        h("h4", null, a.pasosTitulo(a.sistemas[s])),
        h("ol", { clase: "pasos" }, a.pasos[s].map((x) => h("li", null, x))),
        deb && orden(`sudo apt install ./${deb.nombre}`),
        s !== "linux" && l.some((x) => !x.firmado) && h("p", { clase: "nota" }, a.sinFirma)),
      h("div", null, l.map((x) => h("div", { clase: "archivo" },
        h("p", null, h("strong", null, x.nombre), h("small", null, detalle(x))),
        baja(x, a.descargarTitulo, ""),
        h("details", null, h("summary", null, a.sha), orden(x.sha256), h("p", null, a.shaPara), orden(ordenSha[s](x.nombre))))))));
}

export function paginaAyudar(raiz: HTMLElement): () => void {
  const a = t.ayudar;
  const iconos = ["casa", "ayudar", "libro"];
  const caja = h("div", { clase: "bajar" }, cargando());
  const descargar = h("div");
  const internet = h("p");
  const sitio = h("p");
  const equipo = h("li");
  const menos = h("li");
  const enviar = h("p", null, t.cargando);
  const espera = h("p", null, t.cargando);
  /** Una mitad de «lo que cuesta y lo que recibes»: la cifra que manda y sus razones. */
  const mitad = (titulo: string, [cifra, nota]: string[], l: (string | Node)[][]) =>
    h("div", null, h("h2", null, titulo), h("p", { clase: "cifra-grande" }, h("strong", null, cifra), " ", nota),
      h("dl", null, l.map(([n, x]) => h("div", null, h("dt", null, n), h("dd", null, x)))));
  const asunto = (ic: string, titulo: string, ...x: Node[]) => h("div", null, h("h3", null, icono(ic), titulo), h("div", null, x));
  const medidas = (x: Modelo) => {
    const p = pide(x);
    ponTexto(internet, a.internet(junto(p.baja)));
    ponTexto(sitio, a.sitio(p.libres));
    ponTexto(equipo, a.equipo(p.memoria, p.libres));
    // La IA pequeña que trae el programa cabe en 8 GB: si la de la red pide más, quien tenga menos solo puede usarla.
    menos.hidden = p.memoria <= 8;
    ponTexto(menos, a.menos(8));
  };
  medidas(modeloNormal());
  const [luz, ...resto] = a.cuesta;
  raiz.append(
    h("section", { clase: "panel esq portada" },
      h("div", { clase: "cuerpo noche" },
        dibujo3d("ordenador"), h("p", null, sello(Object.values(a.sistemas).join(" · "))), cabecera(a.titulo, a.entrada), caja,
        h("p", { clase: "letra-pequena" }, a.primera, " ", h("strong", null, a.protecciones))),
      h("div", { clase: "hace" }, h("h2", null, a.haceTitulo),
        h("ul", { clase: "zonas con-iconos" }, a.hace.map(([titulo, texto], i) => h("li", null, icono(iconos[i]!), h("h3", null, titulo), h("p", null, texto)))))),
    h("section", { clase: "panel enfrentados" },
      mitad(a.cuestaTitulo, a.cuestaCifra, [luz!, [a.internetTitulo, internet], [a.sitioTitulo, sitio], ...resto]),
      mitad(a.recibesTitulo, a.recibesCifra, [...a.recibes, [a.enviarTitulo, enviar], [a.esperaTitulo, espera]])),
    h("section", { clase: "panel" }, h("h2", null, a.antesTitulo),
      h("div", { clase: "asuntos" },
        asunto("reloj", a.paraTitulo, h("p", null, a.para)),
        asunto("ordenador", a.necesitasTitulo,
          h("ul", { clase: "lista" }, h("li", null, a.necesitas[0]), equipo, h("li", null, a.ensenar, " ", h("a", { href: "#/ias" }, a.ensenarCual)), menos, h("li", null, a.necesitas[1])), h("p", { clase: "tenue" }, a.necesitasNo)),
        asunto("ojo", a.publicoTitulo, h("p", null, a.publico)),
        asunto("mal", a.quitarTitulo, h("p", null, a.quitar)))),
    descargar,
  );

  void directorio().then((d) => {
    void modeloDeHoy(d).then((m) => m?.bytes && medidas(m));
    const red = d?.red.contratos.moneda ? d.red : null;
    const { cuenta, alPrincipio } = t.moneda.pagos;
    ponTexto(espera, `${llegaLoDeHoy(red, red ? semanaDe(red) : 0)} ${cuenta} ${alPrincipio}`);
    void leerSituacion(red).then((s) => ponTexto(enviar, seEnvia(red, s)));
  });

  const aviso = (titulo: string, texto: string) => vaciar(caja, h("div", { clase: "sin-instalador" }, icono("reloj"), h("div", null, h("p", null, h("strong", null, titulo)), h("p", null, texto))));
  json("descargas.json", 8000).then((v) => {
    const d = leerDescargas(v);
    if (!d.archivos.length) return aviso(a.noPublicado, a.noPublicadoTexto);
    const yo = miSistema();
    const hay = (["windows", "mac", "linux"] as Sistema[]).filter((s) => deSistema(d, s).length).sort((x, y) => Number(y === yo) - Number(x === yo));
    const mio = hay[0] === yo ? yo : null;
    const ver = (s: Sistema) => {
      const e = document.getElementById(`para-${s}`) as HTMLDetailsElement;
      e.open = true;
      e.scrollIntoView();
      e.querySelector("summary")!.focus({ preventScroll: true });
    };
    const principal = mio && deSistema(d, mio)[0]!;
    vaciar(caja,
      !yo && h("p", null, a.enMovil),
      h("div", { clase: "botones" },
        principal && baja(principal, a.descargar(a.sistemas[mio!]), "gordo principal"),
        hay.filter((s) => s !== mio).map((s) => h("button", { type: "button", clase: "boton", onclick: () => ver(s) }, a.sistemas[s]))),
      principal && h("p", { clase: "tenue" }, h("span", null, detalle(principal)), h("button", { type: "button", clase: "boton enlace", onclick: () => ver(mio!) }, a.pasosTitulo(a.sistemas[mio!]))));
    vaciar(descargar, panel(a.descargarTitulo, {
      id: "descargar", justo: true,
      extra: h("p", { clase: "tenue" }, d.version && a.version(d.version, d.fecha && fechaIso(d.fecha)), d.aprobada && ` · ${a.aprobada}`, d.codigo && [" · ", fuera(d.codigo, a.codigo)]),
    }, hay.map((s) => bloque(s, deSistema(d, s), s === mio))));
  }, () => aviso(a.noSeSabe, a.noSeSabeTexto));
  return () => {};
}
