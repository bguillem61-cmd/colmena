// Paquete mejora: el código de Python que enseña a la IA, lleva una mesa y comprueba registros, para que viaje dentro del programa.
//
// Así la versión del programa y la del entrenamiento no se separan nunca. Lo pone en el disco interno/ensenar. Lleva solo código y los pocos
// datos que ese código abre: ni pruebas, ni bancos de ejercicios, ni pesos. Una prueba de interno/ensenar sigue los «import» y avisa si falta algo.
package mejora

import "embed"

// Codigo tiene la misma forma que esta carpeta.
//
//go:embed aspirantes.py enjambre/*.py entrenar/*.py comun/*.py abierto/*.py premios/*.py
//go:embed datos/grande/config.json datos/grande/de_serie.json datos/grande/elegidas-red.json datos/grande/receta.json
//go:embed datos/aspirantes/*.json
//go:embed banco/*.py veredicto/*.py examen_base/*.py proxima/*.py
//go:embed enjambre/entorno_pc.json enjambre/requisitos-pc.txt abierto/*.json abierto/REGLAS-2.md proxima/seleccion.json proxima/gastadas.txt veredicto/publicos.json veredicto/hermanos.json
//go:embed banco/fuentes.json banco/instantaneas/frases.jsonl
var Codigo embed.FS
