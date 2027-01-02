// Formas de los datos públicos (interno/perfil, interno/tipos). Todo lo que llega de fuera es dudoso:
// se comprueba al leerlo y lo que falte se queda en undefined.

export interface Contestador {
  nodo: string;
  clave_x: string;
  responsable: string;
  contacto: string;
  pais: string;
  /** Su anuncio firmado, para enseñárselo a la puerta que todavía no lo conozca. */
  sobre?: unknown;
}

export interface Red {
  perfil: { nombre: string; dia: number; rondas_turno: number; aviso: string; min_nodos_pago: number };
  cadena_id: number;
  rpc: string[];
  contratos: {
    liquidador: string;
    moneda: string;
    caja: string;
    boveda: string;
    fondo: string;
    registro: string;
    genesis: number;
    fin: number; // 0 = la moneda no caduca; si no, segundos unix en que una de prueba deja de funcionar
    apertura_maxima: number; // cuándo se abre como muy tarde. La fecha de hoy la dice el contrato: solo puede bajar
  };
  puestos: { dir: string; url: string }[];
  puertas: string[];
  contestadores: Contestador[];
  cuentas_empresa: string[];
  arbitros: string[];
  manifiesto: string;
  campana: string;
  azar: string;
}

export interface Mensaje {
  rol: "sistema" | "usuario" | "asistente";
  texto: string;
}

/** Por dónde se le manda una pregunta a quien contesta: por puertas que no son suyas y, solo si la persona lo acepta, por las que sí. */
export interface Entrada {
  ajenas: string[];
  suyas: string[];
}

export interface Modelo {
  nombre: string;
  origen: string;
  licencia: string;
  parche: { nombre: string; etiqueta: string } | null;
  t_mil?: number;
  /** Lo que ocupa el fichero que baja cada ordenador y la memoria que usa en marcha. */
  bytes?: number;
  memoria?: number;
  /** Está hecho de especialistas: con una tarjeta en la que quepa, la memoria del ordenador casi no hace falta. */
  especialistas?: boolean;
}

const texto = (v: unknown): string => (typeof v === "string" ? v : "");
const numero = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) ? v : 0);
const lista = (v: unknown): any[] => (Array.isArray(v) ? v : []);
const objeto = (v: unknown): Record<string, any> => (typeof v === "object" && v !== null ? (v as any) : {});

/** Solo https, o este mismo ordenador para las pruebas. Quita la barra final. */
export function direccionBuena(v: unknown): string | null {
  try {
    const u = new URL(texto(v));
    const local = u.hostname === "127.0.0.1" || u.hostname === "localhost";
    if (u.protocol !== "https:" && !(u.protocol === "http:" && local)) return null;
    if (u.username || u.password) return null;
    return (u.origin + u.pathname).replace(/\/+$/, "");
  } catch {
    return null;
  }
}

/** La dirección de una puerta. Sin carpetas: con ellas, un solo servidor serían todas las que quisiera. */
export function puertaBuena(v: unknown): string | null {
  const d = direccionBuena(v);
  return d !== null && new URL(d).pathname === "/" ? d : null;
}

/** El número que lleva dentro un nombre prestado: «1-2-3-4.sslip.io» es 1.2.3.4. */
const numeroDe = (h: string) => /(?:^|[.-])(\d{1,3})[.-](\d{1,3})[.-](\d{1,3})[.-](\d{1,3})\.(?:sslip|nip)\.io$/.exec(h)?.slice(1, 5) ?? (/^\d+(\.\d+){3}$/.test(h) ? h.split(".") : null);

/**
 * De quién es una puerta, para contar servidores y no direcciones: con uno solo se tienen todos los nombres y puertos que se quiera. Aquí solo se
 * ve el nombre: su red, si la dice, o las dos últimas partes. En la red de pruebas de una sola máquina, cada puerto hace de servidor.
 */
export function servidorDe(puerta: string): string {
  const u = new URL(puerta);
  if (u.hostname === "127.0.0.1" || u.hostname === "localhost") return u.host;
  return numeroDe(u.hostname)?.slice(0, 3).join(".") ?? (u.hostname.startsWith("[") ? u.hostname.split(":").slice(0, 3).join(":") : u.hostname.split(".").slice(-2).join("."));
}

/** Al azar, pero primero una de cada servidor, después otra de cada uno, y así: por muchas que tenga uno, no va delante de las de los demás. */
export function variadas(l: string[]): string[] {
  const van = new Map<string, number>();
  return l.map((u) => ({ u, k: Math.random() })).sort((a, b) => a.k - b.k).map(({ u }) => {
    const s = servidorDe(u);
    van.set(s, (van.get(s) ?? 0) + 1);
    return { u, vez: van.get(s)! };
  }).sort((a, b) => a.vez - b.vez).map((x) => x.u);
}

export function leerRed(v: unknown): Red {
  const r = objeto(v);
  const p = objeto(r.perfil);
  const c = objeto(r.contratos);
  const buenas = (l: unknown) => lista(l).map(direccionBuena).filter((x): x is string => x !== null);
  const dir = (x: unknown) => (/^0x[0-9a-fA-F]{40}$/.test(texto(x)) ? texto(x).toLowerCase() : "");
  if (!numero(p.dia) || !numero(p.rondas_turno)) throw new Error("red.json incompleto");
  return {
    perfil: {
      nombre: texto(p.nombre),
      dia: numero(p.dia),
      rondas_turno: numero(p.rondas_turno),
      aviso: texto(p.aviso),
      min_nodos_pago: numero(p.min_nodos_pago),
    },
    cadena_id: numero(r.cadena_id),
    rpc: buenas(r.rpc),
    contratos: {
      liquidador: dir(c.liquidador),
      moneda: dir(c.moneda),
      caja: dir(c.caja),
      boveda: dir(c.boveda),
      fondo: dir(c.fondo),
      registro: dir(c.registro),
      genesis: numero(c.genesis),
      fin: numero(c.fin),
      apertura_maxima: numero(c.apertura_maxima),
    },
    puestos: lista(r.puestos).flatMap((x) => {
      const url = direccionBuena(objeto(x).url);
      return url ? [{ dir: dir(objeto(x).dir), url }] : [];
    }),
    puertas: [...new Set(buenas(r.puertas))],
    contestadores: lista(r.contestadores).flatMap((x) => {
      const o = objeto(x);
      return texto(o.nodo) && texto(o.clave_x)
        ? [
            {
              nodo: texto(o.nodo),
              clave_x: texto(o.clave_x),
              responsable: texto(o.responsable),
              contacto: texto(o.contacto),
              pais: texto(o.pais),
            },
          ]
        : [];
    }),
    cuentas_empresa: lista(r.cuentas_empresa).map(dir).filter(Boolean),
    arbitros: lista(r.arbitros).map(dir).filter(Boolean),
    manifiesto: texto(r.manifiesto),
    campana: texto(r.campana),
    azar: texto(r.azar),
  };
}

/** De un manifiesto (tipos.Manifiesto) solo interesa de dónde sale el modelo. */
export function leerModelo(v: unknown): Modelo {
  const m = objeto(objeto(v).modelo);
  const p = objeto(v).parche;
  if (!texto(m.nombre)) throw new Error("manifiesto sin modelo");
  return {
    nombre: texto(m.nombre),
    origen: texto(m.creador) || texto(m.origen),
    licencia: texto(m.licencia),
    parche: p ? { nombre: texto(objeto(p).nombre) || texto(objeto(p).archivo), etiqueta: texto(objeto(p).etiqueta) } : null,
    t_mil: numero(objeto(objeto(v).muestreo).t_mil) || undefined,
    bytes: numero(m.bytes) || undefined,
    memoria: numero(m.memoria) || undefined,
    especialistas: numero(m.especialistas) > 0 || undefined,
  };
}
