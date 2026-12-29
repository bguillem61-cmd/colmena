// Lo poco que se guarda en el dispositivo: idioma, claro u oscuro, aviso aceptado y la última lista de servidores.
// Nunca una pregunta ni una respuesta. Si el navegador no deja guardar, todo sigue funcionando.

const PREFIJO = "rv1.";

export function leer<T>(clave: string): T | null {
  try {
    const v = localStorage.getItem(PREFIJO + clave);
    return v === null ? null : (JSON.parse(v) as T);
  } catch {
    return null;
  }
}

export function guardar(clave: string, v: unknown): void {
  try {
    localStorage.setItem(PREFIJO + clave, JSON.stringify(v));
  } catch {
    // Sin sitio o en modo privado: se pedirá otra vez.
  }
}
