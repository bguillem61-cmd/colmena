// Un planeta hecho de celdas: una encendida por cada ordenador que ayuda. Gira solo, se mueve con el dedo y se enciende donde se toca.
// Está hecho aquí, sin bibliotecas: WebGL 1, una sola malla de celdas con un brillo cada una, y arcos de luz entre las encendidas. No es un
// mapa: qué celdas se encienden no dice dónde está nadie. Sin WebGL sale un dibujo. Con «menos movimiento» se queda quieto.
import { h } from "./dom.ts";
import { dibujo3d } from "./iconos.ts";

const F = 7; // cada cara del icosaedro se parte en F·F triángulos; su dual son las celdas
/** Cuántas celdas tiene: 480 de seis lados y las 12 de cinco que hacen falta para cerrar una esfera. */
export const CELDAS = 10 * F * F + 2;

type V = [number, number, number];
const suma = (...v: V[]): V => v.reduce((a, b) => [a[0] + b[0], a[1] + b[1], a[2] + b[2]], [0, 0, 0]);
const por = (a: V, k: number): V => [a[0] * k, a[1] * k, a[2] * k];
const punto = (a: V, b: V) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const cruz = (a: V, b: V): V => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
const uno = (a: V): V => por(a, 1 / Math.hypot(...a));

export interface Celda {
  centro: V;
  esquinas: V[]; // en el sentido contrario al reloj, vistas desde fuera
}

/** Las celdas de la esfera: alrededor de cada vértice del icosaedro partido, los centros de los triángulos que lo tocan. */
export function celdas(): Celda[] {
  const f = (1 + Math.sqrt(5)) / 2;
  const v = ([[-1, f, 0], [1, f, 0], [-1, -f, 0], [1, -f, 0], [0, -1, f], [0, 1, f], [0, -1, -f], [0, 1, -f], [f, 0, -1], [f, 0, 1], [-f, 0, -1], [-f, 0, 1]] as V[]).map(uno);
  const caras = "0 11 5,0 5 1,0 1 7,0 7 10,0 10 11,1 5 9,5 11 4,11 10 2,10 7 6,7 1 8,3 9 4,3 4 2,3 2 6,3 6 8,3 8 9,4 9 5,2 4 11,6 2 10,8 6 7,9 8 1".split(",").map((x) => x.split(" ").map(Number));
  const por_sitio = new Map<string, { centro: V; alrededor: V[] }>();
  const en = (p: V) => {
    const clave = p.map((x) => Math.round(x * 1e4)).join();
    let c = por_sitio.get(clave);
    if (!c) por_sitio.set(clave, (c = { centro: p, alrededor: [] }));
    return c;
  };
  for (const [a, b, c] of caras) {
    const p = (i: number, j: number) => uno(suma(por(v[a!]!, F - i - j), por(v[b!]!, i), por(v[c!]!, j)));
    const triangulo = (...t: V[]) => {
      const medio = uno(suma(...t));
      for (const x of t) en(x).alrededor.push(medio);
    };
    for (let i = 0; i < F; i++) for (let j = 0; j < F - i; j++) {
      triangulo(p(i, j), p(i + 1, j), p(i, j + 1));
      if (i + j < F - 1) triangulo(p(i + 1, j), p(i + 1, j + 1), p(i, j + 1));
    }
  }
  return [...por_sitio.values()].map(({ centro, alrededor }) => {
    const e1 = uno(cruz(centro, Math.abs(centro[1]) < 0.9 ? [0, 1, 0] : [1, 0, 0]));
    const e2 = cruz(centro, e1);
    const giro = (p: V) => Math.atan2(punto(p, e2), punto(p, e1));
    return { centro, esquinas: alrededor.sort((x, y) => giro(x) - giro(y)) };
  });
}

/** En qué orden se encienden: las primeras, bien repartidas, para que siempre haya alguna a la vista; después, al azar. Siempre el mismo orden. */
function orden(c: Celda[]): number[] {
  const l = c.map((_, i) => i);
  let s = 20270101;
  const azar = (n: number) => Math.floor(((s = (Math.imul(s, 1103515245) + 12345) >>> 0) / 2 ** 32) * n);
  for (let i = l.length - 1; i > 0; i--) {
    const j = azar(i + 1);
    [l[i], l[j]] = [l[j]!, l[i]!];
  }
  const cerca = new Float32Array(c.length).fill(-1); // lo que le falta a cada una para tener una encendida al lado
  for (let k = 0; k < 48; k++) {
    let mejor = k;
    for (let i = k; i < l.length; i++) if (cerca[l[i]!]! < cerca[l[mejor]!]! - 0.12) mejor = i;
    [l[k], l[mejor]] = [l[mejor]!, l[k]!];
    const p = c[l[k]!]!.centro;
    c.forEach((x, i) => (cerca[i] = Math.max(cerca[i]!, punto(x.centro, p))));
  }
  return l;
}

const VER = `
attribute vec3 p,n;attribute float b,s,l;uniform mat3 R;uniform vec4 K;uniform vec4 onda;uniform float f;varying float vb,vs,vl,vo;varying vec3 vn;
void main(){float q=acos(clamp(dot(n,onda.xyz),-1.,1.));vo=onda.w<0.?0.:exp(-pow((q-onda.w)*6.5,2.))*max(0.,1.-onda.w/3.3)*f;
vn=R*n;float sube=smoothstep(.3,.6,vn.z);vec3 r=R*(p*(1.+sube*(.022*min(l,1.)+.05*vo)));vb=b;vs=s;vl=l;float w=3.4-r.z;gl_Position=vec4(r.x*K.x+K.z*w,r.y*K.y+K.w*w,0.,w);}`;
const PINTA = `
precision mediump float;varying float vb,vs,vl,vo;varying vec3 vn;uniform float t;
void main(){float luz=clamp(dot(vn,vec3(-.43,.57,.7)),0.,1.),canto=pow(1.-clamp(vn.z,0.,1.),2.4),marco=smoothstep(.78,.97,vb);
vec3 no=mix(vec3(.045,.03,.125),vec3(.15,.085,.31),luz)+marco*vec3(.17,.10,.34)*(.3+luz);
float v=clamp(vl,0.,1.)*(.88+.12*sin(t*1.6+vs*6.28));vec3 si=mix(vec3(.45,.15,.80),vec3(.83,.58,1.),(1.-vb)*.7+luz*.3)+marco*vec3(.22,.18,.2);
si=mix(si,vec3(1.,.95,1.)-vb*vec3(.1,.28,.02),clamp(vl-1.,0.,1.));
gl_FragColor=vec4(mix(no,si,v)+canto*vec3(.30,.11,.58)+vo*vec3(.85,.62,1.),1.);}`;
const VER_HALO = `
attribute vec3 n;attribute float l;uniform mat3 R;uniform vec4 K;uniform float d;varying float v;
void main(){vec3 r=R*n;r*=1.+.045*smoothstep(.3,.6,r.z);float w=3.4-r.z;v=smoothstep(.02,.4,r.z)*min(l,1.6);gl_Position=vec4(r.x*K.x+K.z*w,r.y*K.y+K.w*w,0.,w);gl_PointSize=d*v/w;}`;
const PINTA_HALO = `
precision mediump float;varying float v;void main(){float a=pow(max(0.,1.-2.*length(gl_PointCoord-.5)),2.4)*.5*min(v,1.);gl_FragColor=vec4(.66*a,.36*a,a,a*.4);}`;
const VER_ARCO = `
attribute vec3 p;attribute vec2 u;uniform mat3 R;uniform vec4 K;varying vec2 vu;varying float v;
void main(){vec3 r=R*p;float w=3.4-r.z;vu=u;v=smoothstep(-.1,.3,r.z);gl_Position=vec4(r.x*K.x+K.z*w,r.y*K.y+K.w*w,0.,w);}`;
const PINTA_ARCO = `
precision mediump float;varying vec2 vu;varying float v;uniform float t;
void main(){float x=fract(t*.16+vu.y)*1.5-.25-vu.x,a=(.13+exp(-x*x*(x>0.?700.:42.)))*v;gl_FragColor=vec4(.86*a,.66*a,a,a*.55);}`;

export interface Planeta {
  nodo: HTMLElement;
  /** Falso si solo es el dibujo: nada de lo de abajo se ve. */
  readonly vivo: boolean;
  /** Falso si se ha quedado quieto él solo, porque en este aparato va a tirones. */
  readonly fluido: boolean;
  /** Enciende n celdas (como mucho, todas). */
  poner(n: number): void;
  /** Enciende la de quien mira, la que esté libre más cerca del centro. */
  encender(): void;
  /** Apaga la de quien mira. */
  apagar(): void;
  /** Una onda que sale de la de quien mira: acaba de hacer algo. */
  onda(): void;
  /** Enciende el planeta entero, desde la de quien mira hacia fuera, o lo devuelve a como está de verdad. */
  llenar(si: boolean): void;
  /** Lo deja quieto o lo vuelve a soltar. Devuelve cómo queda. */
  parado(si: boolean): boolean;
  parar(): void;
}

// Sin tarjeta gráfica lo dibuja el procesador, y puede ahogar la página entera. Se mira en sus dos primeros segundos a la vista: si la mitad de las
// imágenes tardan más de esto, se queda quieto, aquí y en las demás pantallas. Encender celdas sigue funcionando.
const DESPACIO = 60;
let aTirones = false;

/**
 * donde: el centro y el radio en píxeles, dentro de la caja. alEncender: se ha encendido la de quien mira. alPararse: se ha quedado quieto él solo,
 * porque en este aparato va a tirones o porque le ha quitado el dibujo.
 */
export function planeta(donde: (ancho: number, alto: number) => { x: number; y: number; r: number }, alEncender: () => void, alPararse = () => {}): Planeta {
  const lienzo = h("canvas", { "aria-hidden": "true" });
  const nodo = h("div", { clase: "planeta" }, lienzo);
  const menos = matchMedia("(prefers-reduced-motion: reduce)");
  let detenido = false;
  const quieto = () => menos.matches || detenido || aTirones;
  const pasos: number[] = []; // lo que han tardado las primeras imágenes; con ellas se decide una vez
  let mirado = 0;
  const sinEl = (): Planeta => {
    nodo.replaceChildren(dibujo3d("planeta"));
    nodo.classList.add("dibujado");
    return { nodo, vivo: false, fluido: true, poner: () => {}, encender: alEncender, apagar: () => {}, onda: () => {}, llenar: () => {}, parado: (si) => si, parar: () => {} };
  };
  const gl = lienzo.getContext("webgl", { alpha: true, antialias: true, depth: false, powerPreference: "low-power" });
  if (!gl) return sinEl();

  const todas = celdas();
  const turno = orden(todas);
  // Por vértice: sitio, centro de su celda, si es del borde y un número suyo. El brillo va aparte, porque cambia.
  const datos: number[] = [];
  const desde: number[] = [];
  todas.forEach(({ centro, esquinas }, i) => {
    desde.push(datos.length / 8);
    const e = esquinas.map((p) => suma(por(p, 0.9), por(centro, 0.1)));
    const s = ((i * 7919) % 997) / 997;
    for (let k = 0; k < e.length; k++) for (const [p, b] of [[centro, 0], [e[k]!, 1], [e[(k + 1) % e.length]!, 1]] as [V, number][]) datos.push(...p, ...centro, b, s);
  });
  desde.push(datos.length / 8);
  const brillo = new Float32Array(datos.length / 8);
  const ahora = new Float32Array(todas.length); // 0 apagada, 1 encendida, 2 la de quien mira
  const meta = new Float32Array(todas.length);

  const hacer = (v: string, f: string) => {
    const p = gl.createProgram()!;
    for (const [tipo, codigo] of [[gl.VERTEX_SHADER, v], [gl.FRAGMENT_SHADER, f]] as const) {
      const s = gl.createShader(tipo)!;
      gl.shaderSource(s, codigo);
      gl.compileShader(s);
      gl.attachShader(p, s);
    }
    gl.linkProgram(p);
    return p;
  };
  const malla = hacer(VER, PINTA);
  const halo = hacer(VER_HALO, PINTA_HALO);
  const arco = hacer(VER_ARCO, PINTA_ARCO);
  if (![malla, halo, arco].every((p) => gl.getProgramParameter(p, gl.LINK_STATUS))) return sinEl();
  const guardar = (d: Float32Array, uso: number) => {
    const b = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, b);
    gl.bufferData(gl.ARRAY_BUFFER, d, uso);
    return b;
  };
  const bDatos = guardar(new Float32Array(datos), gl.STATIC_DRAW);
  const bBrillo = guardar(brillo, gl.DYNAMIC_DRAW);
  const bCentros = guardar(new Float32Array(todas.flatMap((c) => c.centro)), gl.STATIC_DRAW);
  const bAhora = guardar(ahora, gl.DYNAMIC_DRAW);
  const bArcos = guardar(new Float32Array(0), gl.DYNAMIC_DRAW);
  let deArcos = 0;
  const atributo = (p: WebGLProgram, nombre: string, b: WebGLBuffer | null, n: number, paso = 0, salto = 0) => {
    const a = gl.getAttribLocation(p, nombre);
    gl.bindBuffer(gl.ARRAY_BUFFER, b);
    gl.enableVertexAttribArray(a);
    gl.vertexAttribPointer(a, n, gl.FLOAT, false, paso * 4, salto * 4);
  };

  let giro = 0.4;
  let alza = 0.32;
  let impulso = 0; // lo que sigue girando al soltar
  let t = 0;
  let onda: [V, number] = [[0, 1, 0], -1]; // de dónde sale y cuánto ha avanzado; -1 = no hay
  let suave = true;
  let proxima = 2.5;
  let K = [1, 1, 0, 0];
  let radio = 1;
  let medidas = { x: 0, y: 0, r: 1, ancho: 1, alto: 1 };
  let mia = -1;
  let encendidas = 0;
  let cambia = true;
  let ola: { desde: V; va: number; llena: boolean } | null = null; // la que enciende o apaga el planeta entero, y cuánto ha avanzado
  let lleno = false;
  let reloj = 0;
  let antes = 0;
  let aLaVista = false;
  let vivo = true; // hasta que el aparato le quite el dibujo
  let agarrado: { x: number; y: number; x0: number; y0: number; ms: number } | null = null;

  const vuelta = (): number[] => {
    const [cy, sy, cx, sx] = [Math.cos(giro), Math.sin(giro), Math.cos(alza), Math.sin(alza)];
    return [cy, sx * sy, -cx * sy, 0, cx, sx, sy, -sx * cy, cx * cy]; // por columnas
  };
  const girada = (p: V): V => {
    const m = vuelta();
    return [m[0]! * p[0] + m[3]! * p[1] + m[6]! * p[2], m[1]! * p[0] + m[4]! * p[1] + m[7]! * p[2], m[2]! * p[0] + m[5]! * p[1] + m[8]! * p[2]];
  };

  function medir(): void {
    const { clientWidth: ancho, clientHeight: alto } = nodo;
    if (!ancho || !alto) return;
    const ppp = Math.min(devicePixelRatio || 1, 2);
    const [w, hh] = [Math.round(ancho * ppp), Math.round(alto * ppp)];
    if (lienzo.width !== w || lienzo.height !== hh) [lienzo.width, lienzo.height] = [w, hh]; // ponerle lo mismo también le hace pedir la memoria otra vez
    const d = donde(ancho, alto);
    medidas = { ...d, ancho, alto };
    radio = d.r * ppp;
    const k = d.r * Math.sqrt(3.4 * 3.4 - 1); // así la silueta mide justo el radio pedido
    K = [(2 * k) / ancho, (2 * k) / alto, (2 * d.x) / ancho - 1, 1 - (2 * d.y) / alto];
    pedir();
  }

  function pintar(): void {
    gl!.viewport(0, 0, lienzo.width, lienzo.height);
    gl!.clearColor(0, 0, 0, 0);
    gl!.clear(gl!.COLOR_BUFFER_BIT);
    const R = vuelta();
    const comun = (p: WebGLProgram) => {
      gl!.useProgram(p);
      gl!.uniformMatrix3fv(gl!.getUniformLocation(p, "R"), false, R);
      gl!.uniform4fv(gl!.getUniformLocation(p, "K"), K);
      gl!.uniform1f(gl!.getUniformLocation(p, "t"), t);
    };
    comun(malla);
    gl!.uniform4f(gl!.getUniformLocation(malla, "onda"), ...onda[0], onda[1]);
    gl!.uniform1f(gl!.getUniformLocation(malla, "f"), suave ? 0.4 : 1);
    gl!.disable(gl!.BLEND);
    gl!.enable(gl!.CULL_FACE);
    atributo(malla, "p", bDatos, 3, 8, 0);
    atributo(malla, "n", bDatos, 3, 8, 3);
    atributo(malla, "b", bDatos, 1, 8, 6);
    atributo(malla, "s", bDatos, 1, 8, 7);
    atributo(malla, "l", bBrillo, 1);
    gl!.drawArrays(gl!.TRIANGLES, 0, brillo.length);
    // Las encendidas sobresalen un poco: se pintan otra vez encima, para que una vecina no les muerda el borde. Con casi todas encendidas no hace falta.
    const altas = [...ahora.keys()].filter((i) => ahora[i]! > 0.01);
    if (altas.length < 250) for (const i of altas) gl!.drawArrays(gl!.TRIANGLES, desde[i]!, desde[i + 1]! - desde[i]!);
    gl!.disable(gl!.CULL_FACE);
    gl!.enable(gl!.BLEND);
    gl!.blendFunc(gl!.ONE, gl!.ONE);
    comun(halo);
    gl!.uniform1f(gl!.getUniformLocation(halo, "d"), radio * 1.15);
    atributo(halo, "n", bCentros, 3);
    atributo(halo, "l", bAhora, 1);
    gl!.drawArrays(gl!.POINTS, 0, todas.length);
    if (deArcos && !quieto()) {
      comun(arco);
      atributo(arco, "p", bArcos, 3, 5, 0);
      atributo(arco, "u", bArcos, 2, 5, 3);
      gl!.drawArrays(gl!.LINES, 0, deArcos);
    }
  }

  /** Unos cuantos arcos entre encendidas que no estén ni pegadas ni en la otra punta. */
  function tenderArcos(): void {
    if (!vivo) return;
    const vivas = [...meta.keys()].filter((i) => meta[i]! > 0);
    const l: number[] = [];
    let hechos = 0;
    for (let k = 0; k < vivas.length * 3 && hechos < 26; k++) {
      const a = todas[vivas[(k * 5) % vivas.length]!]!.centro;
      const b = todas[vivas[(k * 11 + 3) % vivas.length]!]!.centro;
      const ang = Math.acos(Math.min(1, punto(a, b)));
      if (ang < 0.35 || ang > 1.7) continue;
      const en = (u: number): V => por(suma(por(a, Math.sin((1 - u) * ang) / Math.sin(ang)), por(b, Math.sin(u * ang) / Math.sin(ang))), 1.012 + 0.14 * ang * Math.sin(Math.PI * u));
      const fase = ((hechos * 37) % 100) / 100;
      for (let i = 0; i < 36; i++) l.push(...en(i / 36), i / 36, fase, ...en((i + 1) / 36), (i + 1) / 36, fase);
      hechos++;
    }
    deArcos = l.length / 5;
    gl!.bindBuffer(gl!.ARRAY_BUFFER, bArcos);
    gl!.bufferData(gl!.ARRAY_BUFFER, new Float32Array(l), gl!.DYNAMIC_DRAW);
  }

  /** La ola del planeta entero: a cada celda le llega cuando pasa por ella. */
  function pasarOla(dt: number): void {
    if (!ola) return;
    ola.va = quieto() ? Math.PI : ola.va + dt * 1.5;
    todas.forEach((c, i) => {
      if (i !== mia && Math.acos(Math.max(-1, Math.min(1, punto(c.centro, ola!.desde)))) <= ola!.va) meta[i] = ola!.llena || deVerdad(i) ? 1 : 0;
    });
    cambia = true;
    if (ola.va >= Math.PI) {
      ola = null;
      tenderArcos();
    }
  }

  /** Acerca el brillo de cada celda a lo que le toca. */
  function avanzar(dt: number): void {
    pasarOla(dt);
    if (!cambia) return;
    cambia = false;
    const k = quieto() ? 1 : Math.min(1, dt * 5);
    for (let i = 0; i < todas.length; i++) {
      const falta = meta[i]! - ahora[i]!;
      if (!falta) continue;
      ahora[i] = Math.abs(falta) < 0.01 ? meta[i]! : ahora[i]! + falta * k;
      if (ahora[i] !== meta[i]) cambia = true;
      brillo.fill(ahora[i]!, desde[i]!, desde[i + 1]!);
    }
    gl!.bindBuffer(gl!.ARRAY_BUFFER, bBrillo);
    gl!.bufferSubData(gl!.ARRAY_BUFFER, 0, brillo);
    gl!.bindBuffer(gl!.ARRAY_BUFFER, bAhora);
    gl!.bufferSubData(gl!.ARRAY_BUFFER, 0, ahora);
  }

  function vigilar(paso: number): void {
    if (mirado >= 2000) return;
    pasos.push(paso);
    mirado += paso;
    if (mirado < 2000 || pasos.filter((x) => x > DESPACIO).length * 2 <= pasos.length) return;
    aTirones = true;
    alPararse();
  }

  function cuadro(ms: number): void {
    reloj = 0;
    if (!quieto()) vigilar(ms - antes);
    const dt = Math.min(0.05, (ms - antes) / 1000 || 0);
    antes = ms;
    if (!quieto()) {
      t += dt;
      if (!agarrado) {
        giro += dt * (0.1 + impulso);
        impulso *= Math.exp(-dt * 2.2);
      }
      if (onda[1] >= 0) onda[1] = onda[1] > 3.3 ? -1 : onda[1] + dt * (suave ? 1.1 : 1.9);
      else if (encendidas && t > proxima) { // de vez en cuando, una onda sale de alguna encendida
        onda = [todas[turno[Math.floor(t * 7) % encendidas]!]!.centro, 0];
        suave = true;
        proxima = t + 7;
      }
    }
    avanzar(dt);
    pintar();
    if (!quieto() || cambia) pedir();
  }
  function pedir(): void {
    if (!reloj && aLaVista && !document.hidden) reloj = requestAnimationFrame(cuadro);
  }

  const libre = (i: number) => meta[i] !== 1;
  const deVerdad = (i: number) => turno.indexOf(i) < encendidas;
  function laMia(i: number): void {
    if (mia >= 0) meta[mia] = lleno || deVerdad(mia) ? 1 : 0;
    mia = i;
    meta[i] = 2;
    onda = [todas[i]!.centro, 0];
    suave = false;
    cambia = true;
    tenderArcos();
    navigator.vibrate?.(12);
    pedir();
    alEncender();
  }

  /** La celda que hay bajo un punto de la caja, o -1. */
  function bajo(x: number, y: number): number {
    const k = medidas.r * Math.sqrt(3.4 * 3.4 - 1);
    const [a, b] = [(x - medidas.x) / k, (medidas.y - y) / k]; // el rayo sale de (0, 0, 3,4) hacia (a, b, −1)
    const A = a * a + b * b + 1;
    const d = 3.4 * 3.4 - A * (3.4 * 3.4 - 1);
    if (d < 0) return -1;
    const s = (3.4 - Math.sqrt(d)) / A;
    const p: V = [a * s, b * s, 3.4 - s];
    let [mejor, cual] = [-2, -1];
    todas.forEach((c, i) => {
      const q = punto(girada(c.centro), p);
      if (q > mejor) [mejor, cual] = [q, i];
    });
    return cual;
  }

  lienzo.addEventListener("pointerdown", (e) => {
    agarrado = { x: e.clientX, y: e.clientY, x0: e.clientX, y0: e.clientY, ms: e.timeStamp };
    impulso = 0;
    lienzo.setPointerCapture(e.pointerId);
  });
  lienzo.addEventListener("pointermove", (e) => {
    if (!agarrado) return;
    const g = (e.clientX - agarrado.x) / medidas.r;
    giro += g;
    if (e.pointerType === "mouse") alza = Math.max(-1.1, Math.min(1.1, alza + (e.clientY - agarrado.y) / medidas.r));
    impulso = Math.max(-4, Math.min(4, 0.6 * impulso + 0.4 * g * 60));
    Object.assign(agarrado, { x: e.clientX, y: e.clientY });
    pedir();
  });
  lienzo.addEventListener("pointerup", (e) => {
    const a = agarrado;
    agarrado = null;
    if (!a || e.timeStamp - a.ms > 500 || Math.hypot(e.clientX - a.x0, e.clientY - a.y0) > 8) return;
    const c = nodo.getBoundingClientRect();
    const i = bajo(e.clientX - c.left, e.clientY - c.top);
    if (i >= 0 && libre(i)) laMia(i);
    else if (i >= 0) {
      onda = [todas[i]!.centro, 0];
      pedir();
    }
  });
  lienzo.addEventListener("pointercancel", () => (agarrado = null));
  // Un móvil justo de memoria se lo puede quitar a medias. Queda el dibujo fijo, y no se le pide que lo devuelva (preventDefault): vendría vacío.
  lienzo.addEventListener("webglcontextlost", () => {
    vivo = false;
    parar();
    sinEl();
    alPararse();
  });
  const mira = new IntersectionObserver((l) => {
    aLaVista = l.at(-1)!.isIntersecting;
    antes = performance.now();
    pedir();
  });
  const mide = new ResizeObserver(medir);
  const alVolver = () => ((antes = performance.now()), pedir());
  mira.observe(nodo);
  mide.observe(nodo);
  document.addEventListener("visibilitychange", alVolver);
  menos.addEventListener("change", alVolver);

  function parar(): void {
    cancelAnimationFrame(reloj);
    mira.disconnect();
    mide.disconnect();
    document.removeEventListener("visibilitychange", alVolver);
    menos.removeEventListener("change", alVolver);
    aLaVista = false;
  }

  return {
    nodo,
    get vivo() {
      return vivo;
    },
    get fluido() {
      return !aTirones;
    },
    poner(n) {
      encendidas = Math.max(0, Math.min(Math.floor(n) || 0, todas.length)); // lo dicen los servidores: puede venir cualquier número
      if (!lleno && !ola) {
        meta.fill(0);
        for (const i of turno.slice(0, encendidas)) meta[i] = 1;
      }
      if (mia >= 0) meta[mia] = 2;
      cambia = true;
      tenderArcos();
      pedir();
    },
    encender() {
      let [mejor, cual] = [-2, -1];
      todas.forEach((c, i) => {
        const g = girada(c.centro);
        const q = g[2] - 0.35 * Math.abs(g[0] - 0.12);
        if (libre(i) && q > mejor) [mejor, cual] = [q, i];
      });
      if (cual >= 0) laMia(cual);
    },
    apagar() {
      if (mia < 0) return;
      meta[mia] = deVerdad(mia) ? 1 : 0;
      mia = -1;
      cambia = true;
      tenderArcos();
      pedir();
    },
    onda() {
      if (mia < 0) return;
      onda = [todas[mia]!.centro, 0];
      suave = false;
      pedir();
    },
    llenar(si) {
      lleno = si;
      const desde = mia >= 0 ? todas[mia]!.centro : ([0, 1, 0] as V);
      ola = { desde, va: 0, llena: si };
      onda = [desde, 0];
      suave = false;
      pedir();
    },
    parado(si) {
      detenido = si;
      pedir();
      return si;
    },
    parar,
  };
}
