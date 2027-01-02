// Si en el servidor hay una página distinta de la que está abierta. Que se renueve la copia para abrir sin conexión no lo dice: quien vuelve tras un
// cambio ya tiene la nueva, y la copia se renueva después.

/** De una página, lo que la distingue: el nombre de sus ficheros, que sale de su contenido, y la red que lleva dentro. */
const senas = (d: Document): string =>
  [...[...d.querySelectorAll('script[src], link[rel="stylesheet"]')].map((e) => e.getAttribute("src") ?? e.getAttribute("href")), d.getElementById("red")?.textContent].join("\n");

async function hayOtra(): Promise<boolean> {
  try {
    const r = await fetch(new URL(".", document.baseURI).href, { cache: "no-store", credentials: "omit" });
    if (!r.ok) return false;
    const suya = new DOMParser().parseFromString(await r.text(), "text/html");
    return suya.getElementById("red") !== null && senas(suya) !== senas(document); // otra cosa con esa dirección (un aviso de la wifi del hotel) no cuenta
  } catch {
    return false; // ahora no se sabe
  }
}

/**
 * Cuando se renueva la copia, avisa si la página que hay es otra. Que se ha renovado solo se oye una vez, y justo entonces se puede cortar la conexión o
 * estar el servidor a medio cambiar: por eso se vuelve a mirar al poco y cada vez que se vuelve a la pestaña, hasta que se vea otra.
 */
export function alRenovarse(avisa: () => void): void {
  let visto = false;
  const mira = async () => {
    if (visto || !(await hayOtra()) || visto) return;
    visto = true;
    avisa();
  };
  for (const ms of [0, 3000, 30_000]) setTimeout(mira, ms);
  document.addEventListener("visibilitychange", () => document.hidden || void mira());
}
