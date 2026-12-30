# Una IA abierta que mejora con los ordenadores de todos

Descargas un programa, pulsas «Empezar» y tu ordenador ayuda a mejorar una IA de código abierto. Solo cuenta el trabajo útil y comprobado.

**Estado: en construcción.** La red todavía no está abierta y hoy no se gana nada por participar: la moneda con la que se quiere reconocer ese trabajo no existe,
y solo se prueba en simulación. No ha habido auditoría externa. Esto no es una oferta ni un libro blanco, y nadie promete que la moneda vaya a valer nada.

## Lo que hay aquí

| Carpeta | Qué es |
|---|---|
| `cmd/red`, `interno` | El programa: hace el trabajo, lo comprueba, lleva las cuentas y contesta preguntas |
| `contratos` | Los contratos de la moneda, con sus pruebas. 85 de cada 100 monedas son para quien trabaja, 10 para la empresa, bloqueadas un año, y 5 para un fondo común |
| `web` | La página y la ventana del programa |
| `mejora` | Cómo se mejora la IA: ejercicios, entrenamiento y exámenes |
| `pruebas` | Las pruebas de toda la red, también con averías a propósito, y su [registro](pruebas/resultados/REGISTRO.md), con lo que ha fallado |
| `despliegue` | Cómo se montan los servidores |

## Para entenderlo

- [Lo que todavía no es verdad](docs/limites.md). Léelo antes que nada.
- [Quién controla cada parte](docs/quien-controla.md) y qué tiene que pasar para que deje de controlarla. También
  [cómo publicar una versión del programa sin nosotros](docs/publicar-una-version.md).
- [Cómo comprobar tú las cuentas](docs/comprobar.md), con dos programas distintos.
- [Cómo enseñar a la IA con tu tarjeta gráfica, o llevar una mesa](docs/ensenar.md), [cómo contestar preguntas con tu ordenador](docs/contestar.md),
  [cómo montar tu propia entrada a la red](docs/montar-una-puerta.md) y [cómo comprobar el trabajo de otros](docs/ser-arbitro.md). Ni enseñar, ni
  contestar, ni montar una mesa o una entrada necesita nuestro permiso.
- [El problema de fondo](docs/problema-abierto.md): cómo sacar la mejor IA posible de muchos ordenadores distintos, y lo que hemos medido.

Por dentro: [protocolo](spec/PROTOCOLO.md), [contratos](spec/CONTRATOS.md) y [cómo se comprueba que una respuesta salió de la IA acordada](spec/MOTOR.md).

## De dónde sale la IA

De [Qwen3.5-4B](https://huggingface.co/Qwen/Qwen3.5-4B), de Alibaba, con licencia Apache 2.0. No la hemos creado nosotros. El proyecto la mejora con ejercicios
que corrige un programa y con sus propias respuestas. No se usan datos personales ni respuestas de otras IA cerradas.

## Construirlo

Hace falta Go 1.27 y Node 22.

```bash
(cd web && npm ci && npm run publicar)
go build -o red ./cmd/red
./red app
```

Licencia: Apache 2.0.

---

**In English.** An open AI that improves with everyone's computers. The program runs an open model on your machine and does checkable work for the network. The network is
not open yet and nobody earns anything today: the coin meant to reward that work does not exist and is only tested in simulation. There has been no external audit.
Documentation is in Spanish for now; the program and the website are in Spanish and English.
