// Qué red hay y por dónde se entra. Orden: la red escrita dentro de la página al publicarla; si no hay, esta
// misma dirección, las puertas de config.json y, si nada contesta, la última lista que se leyó bien.
//
// red.json trae las claves de los equipos que contestan: quien lo sirve podría poner la suya y leer las
// preguntas. Con la red dentro de la página, para eso ya tendría que cambiar la página entera.
import { guardar, leer } from "../guardar.ts";
import { local } from "../local.ts";
import { sha256Hex } from "./bytes.ts";
import { alFinal, callada, diceQueNo, json, laPrimera, leerCuerpo, limite, pronto } from "./pedir.ts";
import { direccionBuena, leerModelo, leerRed, type Modelo, puertaBuena, type Red, variadas } from "./tipos.ts";

export interface Directorio {
  red: Red;
  /** sha256 del manifiesto con el que contesta hoy la red, según una puerta: puede no ser ya el de red.json. */
  modelo: string;
  /**
   * Puertas en el orden en que se prueban. La primera es la que sirve esta página, si está en la red. Detrás van las que ya se conocían
   * de otro día y, si es una puerta de otra persona, la que sirve la página: así se sigue aunque no quede ninguna de red.json.
   */
  puertas: string[];
  /** Falso si la lista es una copia guardada porque nadie contesta. */
  reciente: boolean;
  /** Quién dice llevar el servidor que enseña esta página, si no está en la lista ("" = no lo dice). Si está, null. */
  ajena: string | null;
  /** Ese servidor no dice lo mismo que la página sobre quién contesta: no se le pregunta nada a nadie. */
  contradice: boolean;
}

export const base = () => new URL(".", document.baseURI).href.replace(/\/$/, "");

function barajar<T>(l: T[]): T[] {
  const r = [...l];
  for (let i = r.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [r[i], r[j]] = [r[j]!, r[i]!];
  }
  return r;
}

/** Las que contestaron otro día (red/contestadores.ts), al azar y antes una de cada servidor. */
const conocidas = (): string[] => {
  const l = leer<unknown>("puertas");
  return variadas((Array.isArray(l) ? l : []).map(puertaBuena).filter((x): x is string => x !== null));
};

const sinRepetir = (...l: string[]) => [...new Set(l)];

let noLaHay = true; // la última vez que se buscó, todos dijeron que ahí no hay ninguna red

/**
 * Cuando directorio() no trae nada: si es que todavía no hay ninguna red abierta o, falso, que no se ha llegado a quien lo sabe. No es lo mismo: a
 * quien tiene la conexión caída no se le puede decir que la red no existe.
 */
export const noHayRed = (): boolean => noLaHay;

let promesa: Promise<Directorio | null> | null = null;
let leido = 0;

export function directorio(forzar = false): Promise<Directorio | null> {
  const edad = Date.now() - leido;
  if (promesa && !forzar && edad < 5 * 60_000) return promesa;
  leido = Date.now();
  const nueva = buscar().then((d) => {
    if (!d?.reciente) leido = 0; // no se ha podido leer: la próxima vez se vuelve a pedir
    return d && conLaQueSirve(d);
  });
  if (!promesa || edad > 3600_000) return (promesa = nueva);
  const antes = promesa; // vale mientras se refresca por detrás: nadie espera a un servidor que tarda, salvo quien lo fuerza
  void nueva.then((d) => {
    if (d && promesa === antes) promesa = nueva;
  });
  return forzar ? nueva : antes.then((d) => d ?? nueva);
}

/** La red escrita dentro de la página (fijar-red.mjs), o null. Dentro del programa manda el red.json del programa. */
function redDentro(): Red | null {
  const v = local ? null : JSON.parse(document.getElementById("red")?.textContent || "null");
  return v && leerRed(v);
}

const redDe = (puerta: string, ms: number): Promise<Pick<Directorio, "red" | "modelo">> =>
  json(`${puerta}/v1/red`, ms).then((v) => {
    const red = leerRed(v?.red ?? v);
    return { red, modelo: typeof v?.modelo === "string" && /^[0-9a-f]{64}$/.test(v.modelo) ? v.modelo : red.manifiesto };
  });

/** Lo pregunta a unas pocas puertas, si la página no la da una. */
const modeloSegun = (puertas: string[]): Promise<string | null> => laPrimera(alFinal(puertas).slice(0, 3), async (p) => (await redDe(p, 3000)).modelo);

/**
 * La puerta que enseña la página acaba de contestar. Si es de otra persona va la primera: las de red.json pueden no existir ya, y con ella sola
 * tiene que funcionar todo.
 */
function conLaQueSirve(d: Directorio): Directorio {
  const suya = base();
  return d.ajena === null ? d : { ...d, puertas: [suya, ...d.puertas.filter((x) => x !== suya)] };
}

/** Otra red, u otra clave para un equipo que la página ya conoce: miente, o una de las dos listas es vieja. */
function noCasan(dentro: Red, dicha: Red): boolean {
  const clave = new Map(dentro.contestadores.map((c) => [c.nodo.toLowerCase(), c.clave_x]));
  return dicha.contratos.liquidador !== dentro.contratos.liquidador ||
    dicha.contestadores.some((c) => (clave.get(c.nodo.toLowerCase()) ?? c.clave_x) !== c.clave_x);
}

/**
 * Quién dice llevar el servidor que enseña la página; sin comillas, para que no pueda salirse de las nuestras. Que
 * diga ser una puerta del proyecto no vale: un intermediario pasa sus respuestas tal cual. Solo cuenta la dirección.
 */
async function quienLleva(propia: string): Promise<string> {
  const quien = (await json(`${propia}/v1/estado`, 4000).catch(() => null))?.puerta?.responsable;
  return typeof quien === "string" ? quien.replace(/[\s"“”«»]+/g, " ").trim().slice(0, 80) : "";
}

async function buscar(): Promise<Directorio | null> {
  const propia = base();
  let dentro: Red | null;
  try {
    dentro = redDentro();
  } catch {
    return null; // está mal escrita: mejor decir que no hay red que usar otra sin avisar
  }
  if (dentro) {
    const mia = dentro.puertas.includes(propia);
    const dicha = await redDe(propia, callada(propia) ? 1500 : 4000).catch(() => null); // null: no es una puerta, sino un alojamiento corriente
    const puertas = sinRepetir(...(mia ? [propia] : []), ...barajar(dentro.puertas.filter((x) => x !== propia)), ...conocidas(), ...(dicha ? [propia] : []));
    const segun = dicha ? null : modeloSegun(puertas);
    const d: Directorio = {
      red: dentro,
      modelo: (dicha ? dicha.modelo : await pronto(segun!, 1500)) ?? dentro.manifiesto,
      puertas,
      reciente: true,
      ajena: dicha && !mia ? await quienLleva(propia) : null,
      contradice: dicha !== null && noCasan(dentro, dicha.red),
    };
    void segun?.then((m) => m && (d.modelo = m)); // si ha tardado, desde que se sepa
    return d;
  }
  const config: any = await json("config.json", 5000).catch(() => null);
  const fijas: string[] = (Array.isArray(config?.puertas) ? config.puertas : [])
    .map(direccionBuena)
    .filter((x: string | null): x is string => x !== null);
  let todosDicenQueNo = true;
  for (const p of [propia, ...fijas]) {
    try {
      const { red, modelo } = await redDe(p, 6000);
      guardar("red", red);
      const mia = p === propia && (red.puertas.includes(propia) || !red.puertas.length);
      const otras = barajar([...new Set([...red.puertas, ...fijas])].filter((x) => x !== propia));
      return {
        red,
        modelo,
        puertas: sinRepetir(...(mia ? [propia] : []), ...otras, ...conocidas(), p),
        reciente: true,
        ajena: p === propia && !mia && !local ? await quienLleva(propia) : null,
        contradice: false,
      };
    } catch (e) {
      // Esta no contesta o no trae una red: se prueba la siguiente.
      todosDicenQueNo &&= diceQueNo(e);
    }
  }
  noLaHay = todosDicenQueNo;
  const vieja = leer<unknown>("red");
  if (!vieja) return null;
  try {
    const red = leerRed(vieja);
    return { red, modelo: red.manifiesto, puertas: sinRepetir(...barajar(red.puertas), ...conocidas()), reciente: false, ajena: null, contradice: false };
  } catch {
    return null;
  }
}

const modelos = new Map<string, Promise<Modelo | null>>();

/** De dónde sale el modelo, según el manifiesto. Se comprueba que el contenido es el del resumen. */
export function modeloDe(sha: string, puertas: string[]): Promise<Modelo | null> {
  if (!/^[0-9a-f]{64}$/.test(sha)) return Promise.resolve(null);
  let p = modelos.get(sha);
  if (!p) {
    p = pedirModelo(sha, puertas);
    modelos.set(sha, p);
    void p.then((m) => m === null && modelos.delete(sha));
  }
  return p;
}

async function pedirModelo(sha: string, puertas: string[]): Promise<Modelo | null> {
  const visto = leer<Modelo>(`modelo.${sha}`);
  if (visto && typeof visto.nombre === "string") return visto;
  return laPrimera([...new Set([base(), ...puertas])], async (u) => {
    const l = limite(10_000);
    try {
      const r = await fetch(`${u}/v1/ficheros/${sha}`, { credentials: "omit", signal: l.signal });
      if (!r.ok) return null;
      const b = await leerCuerpo(r, 1024 * 1024);
      if ((await sha256Hex(b)) !== sha) return null; // no es el manifiesto pedido
      const m = leerModelo(JSON.parse(new TextDecoder().decode(b)));
      guardar(`modelo.${sha}`, m);
      return m;
    } finally {
      l.soltar();
    }
  });
}
