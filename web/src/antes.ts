// Se carga antes que los estilos y sin esperar a nada: así la página no aparece un instante con los colores que no son.
import { ponerTema, temaElegido } from "./tema.ts";

ponerTema(temaElegido());
