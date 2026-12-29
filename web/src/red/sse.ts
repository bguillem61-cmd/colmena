// Lector de «text/event-stream» sobre fetch. Avisa también de los comentarios («: sigo»), que son la
// señal de que el servidor sigue vivo.

export interface Evento {
  tipo: string;
  datos: string;
}

/** Letras sin acabar un evento. Nadie manda más de buena fe: se corta antes de llenar la memoria. */
const MAX_EVENTO = 512 * 1024;

export class LectorSSE {
  private resto = "";
  private tipo = "";
  private datos: string[] = [];
  private largo = 0; // letras guardadas en datos
  private bom = true;

  /** Añade texto recibido y devuelve los eventos completos. Un comentario sale con tipo ":". */
  poner(s: string): Evento[] {
    const r: Evento[] = [];
    if (this.bom && s) {
      this.bom = false;
      if (s.charCodeAt(0) === 0xfeff) s = s.slice(1);
    }
    this.resto += s;
    // El último \r puede ser la mitad de un \r\n: se espera a lo siguiente.
    const lineas = this.resto.split(/\r\n|\n|\r(?!$)/);
    this.resto = lineas.pop()!;
    for (const l of lineas) {
      if (l === "") {
        if (this.datos.length) r.push({ tipo: this.tipo || "message", datos: this.datos.join("\n") });
        this.tipo = "";
        this.datos = [];
        this.largo = 0;
      } else if (l[0] === ":") {
        r.push({ tipo: ":", datos: l.slice(1).trim() });
      } else {
        const i = l.indexOf(":");
        const campo = i < 0 ? l : l.slice(0, i);
        let v = i < 0 ? "" : l.slice(i + 1);
        if (v[0] === " ") v = v.slice(1);
        if (campo === "event") this.tipo = v;
        else if (campo === "data") {
          this.datos.push(v);
          this.largo += v.length + 1;
        }
      }
    }
    if (this.largo + this.resto.length > MAX_EVENTO) throw new Error("evento demasiado largo");
    return r;
  }
}

/** Recorre los eventos de una respuesta hasta que se cierra. */
export async function* eventos(r: Response): AsyncGenerator<Evento> {
  if (!r.body) throw new Error("respuesta sin cuerpo");
  const l = r.body.getReader();
  const d = new TextDecoder();
  const s = new LectorSSE();
  try {
    for (;;) {
      const { done, value } = await l.read();
      if (done) return;
      for (const e of s.poner(d.decode(value, { stream: true }))) yield e;
    }
  } finally {
    l.cancel().catch(() => {});
  }
}
