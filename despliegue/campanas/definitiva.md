# Los ejercicios de la campaña que se paga

6.000 ejercicios, 750 de cada uno de los ocho tipos que practica el modelo grande (`mejora/datos/grande/practica.jsonl`, de Reasoning Gym 0.1.25, licencia Apache-2.0):
`palindrome_generation`, `manipulate_matrix`, `pool_matrix`, `decimal_arithmetic`, `spiral_matrix`, `complex_arithmetic`, `polynomial_multiplication` y `string_manipulation`.

- Cada tarea lleva 2 intentos de hasta 1.024 fichas, que es lo más que admite el programa (`MaxFichas`, en `interno/tipos`). Los corrige un programa, sin que opine nadie.
- De cada tipo entran los 750 con el sha256 de su id más bajo: nadie los elige a mano. Se quedan fuera los 800 últimos de la bolsa, que tampoco practica nadie.
- Los contesta el modelo que usa la red, con lo que ya ha aprendido (`spec/manifiestos/qwen3.6-35b-a3b-red-1.json`). Hace falta un ordenador que lo mueva; el resto habla con el modelo pequeño y no gana por eso.
- `banco-definitivo.jsonl`, sha256 `a71ed4286e277c9ff1e7ed8aae62944a0f5b86ffa5574ac070ccc0e848b7e83f`.

Para volver a hacerla, y tiene que salir igual:

```sh
python3 -B despliegue/campanas/hacer.py mejora/datos/grande/practica.jsonl --quitar-ultimos 800 --nombre "primera campaña" \
  --salida despliegue/campanas/definitiva --de-cada 750 --intentos 2 --max-fichas 1024
mv despliegue/campanas/banco-definitiva.jsonl despliegue/campanas/banco-definitivo.jsonl
```

La de la prueba cerrada es la misma receta, más corta: `--nombre "prueba cerrada" --salida despliegue/campanas/ensayo-cerrado --de-cada 40 --intentos 1 --max-fichas 512`.

**Lo que no está medido.** Con los ejercicios de antes, hechos para el modelo pequeño, se calculó cuánto más gana quien elige solo los que mejor pagan. Con estos no se ha repetido. Quien pide trabajo no
elige: se lo da el azar público. Pero darse de alta muchas veces para coger el mejor lote sigue siendo posible, y lo que saca con eso, aquí, no se sabe. En la red, esta parte y lo demás que no es enseñar
se llevan 30 de cada 100 monedas.
