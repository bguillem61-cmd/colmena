// Paquete web: la página ya construida, para que la sirvan las puertas y el programa de escritorio.
//
// La carpeta dist la crea «npm run build». Contrato con el programa: API_LOCAL.md. Datos que la
// página lee de cada puerta: API_ESTADO.md.
package web

import "embed"

// Dist contiene la carpeta «dist». Para servirla: fs.Sub(web.Dist, "dist").
//
//go:embed all:dist
var Dist embed.FS
