# Piezas y dueños

Todos trabajan en el mismo árbol. Cada pieza solo escribe en sus carpetas. Nadie salvo el director toca `spec/`,
`go.mod`, `go.sum`, `interno/{tipos,sobre,sorteo,merkle,azar,cifrado,perfil}` ni usa git para cambiar nada.
Si falta algo en una pieza ajena, se define una interfaz pequeña propia y se anota en el informe final.

| Pieza | Carpetas | Ofrece |
|---|---|---|
| contratos | `contratos/` | `contratos/abi/<Nombre>.json` (abi) y `.bin` (código de creación en hex) |
| cadena | `interno/cadena`, `interno/cartera`, `cmd/red/{desplegar,cartera}.go` | `cadena.Abrir(red perfil.Red, clave *ecdsa.PrivateKey) (cadena.Cadena, error)`; `cadena.Desplegar(...)`; `cartera.Crear/Abrir` (12 palabras; ruta m/44'/60'/0'/0/0 = cuenta, /1 = nodo) |
| motor | `interno/motor/{llama,plantilla,detector,elegir_equipo}*.go`, `interno/descarga`, `spec/manifiestos` (permiso especial) | `motor.AbrirLlama(cfg) (Motor, error)`; `motor.Entrada(ctx, m Motor, man tipos.Manifiesto, []Mensaje) ([]int32, error)`; `descarga.Fichero(ctx, dir, nombre, sha256, bytes, fuentes, avance)` |
| puestos | `interno/libro`, `interno/asiento`, `cmd/red/comprobar.go` | `libro` (funciones puras); `asiento.Nuevo(asiento.Config) (*Asiento, error)`, `Rutas() http.Handler`, `Correr(ctx) error` |
| red | `interno/puerta`, `interno/nodo`, `interno/cliente`, `cmd/red/{nodo,servidor}.go` | `puerta.Nuevo(puerta.Config)`, `Rutas()`, `Correr(ctx)`; `nodo.Nuevo(nodo.Config)`, `Correr(ctx)`, `Estado()`, `Pausar(motivo)`, `Seguir()`; `cliente.Nuevo(red)`, `Preguntar(ctx, []motor.Mensaje, cliente.Opciones, func(string)) (cliente.Resultado, error)` |
| web | `web/` | `web/dist/` estático y `web/embed.go` (`package web`, `var Dist embed.FS`) |
| programa | `interno/app`, `interno/puente`, `cmd/red/{main,app,puente}.go`, `instaladores/`, `.github/workflows/`, `herramientas/` | `red` completo e instaladores |
| mejora | `mejora/` | bancos JSONL con procedencia, correctores, exámenes, entrenamiento |

`cmd/red`: cada fichero registra su orden con `func init() { ordenes["nombre"] = orden{"ayuda en una línea", funcion} }`
donde `type orden struct { ayuda string; correr func(ctx context.Context, args []string) error }` y
`var ordenes = map[string]orden{}` viven en `cmd/red/main.go`.

Reglas de código: Go con `gofmt` y `go vet` limpios, sin cgo; nombres y comentarios en español sencillo; errores que
una persona no técnica entienda; ningún fallo callado; ningún resultado inventado o simulado sin decirlo. Todo
transporte HTTP propio conserva `http.ProxyFromEnvironment`. Pruebas junto al código (`go test ./...`; el modelo de
mentira solo con `-tags pruebas`). Solo un proceso con modelo real a la vez: `flock /tmp/modelo.lock orden…`.
Los textos públicos no mencionan precio, ganancias, inversión, venta, bolsa ni ninguna plataforma de cambio.
