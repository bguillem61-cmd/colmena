// Se carga antes que los estilos y sin esperar a nada: así la página no aparece un instante con los colores que no son.
import { ponerTema, temaElegido } from "./tema.ts";

ponerTema(temaElegido());

// Si el fichero grande no llega, o este navegador no lo entiende, la página se quedaría en blanco sin una palabra. Lo que se lee mientras carga va
// escrito en index.html, y la página lo quita al arrancar: si sigue ahí, se ofrece volver a cargarla.
function ofrecer(): void {
  const b = document.getElementById("recargar");
  if (!b) return;
  b.hidden = false;
  b.onclick = () => location.reload();
}

addEventListener("error", () => { // con true se oye también el de un fichero que no ha llegado
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", ofrecer);
  else ofrecer();
}, true);
setTimeout(ofrecer, 10_000);
