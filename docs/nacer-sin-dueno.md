# Cómo nace la red sin que mande nadie

Nueve puestos aprueban los pagos, las notas de la IA y las versiones del programa. Hacen falta seis para aprobar y bastan tres para parar. Si fueran de quien hizo la red, mandaría esa persona. Por eso no los elige nadie: **salen de un sorteo público.**

*La red todavía no está abierta. Esto dice cómo nacerá.* Lo ensayamos tres veces el 31 de diciembre de 2026, con servidores de verdad en unos diez países y una cadena de mentira. Los que se presentaban éramos nosotros, y las llaves de los nueve puestos también eran nuestras.
La primera vez faltó uno de los nueve y entró el suplente; esa red la paramos antes de que llegara a pagar. Las otras dos siguieron, y pagaron, sin el servidor de la cuenta que las creó.

## Los cuatro pasos

1. **Un ensayo público, con monedas que no valen nada.** Dura varias semanas. Empieza en un servidor de quien lanza la red. La gente enseña a la IA y enciende los suyos.
2. **El sorteo.** Entra quien cumpla las reglas, que se publican antes de empezar:
   - ha enseñado a la IA, con trabajo comprobado, en tres semanas distintas o más;
   - tiene un servidor encendido que contesta;
   - tiene un ordenador voluntario que ha repasado bien el trabajo de otros. Uno muy lento casi no puede: hacen falta unos 6 trozos de palabra por segundo ([por qué](limites.md#comprobaciones));
   - no es una de las cuentas de la empresa que hizo el programa.

   Cuanto más trabajo comprobado, más papeletas. El azar es un número público que sale después de cerrar la lista. Cualquiera puede repetir el sorteo en su ordenador y le sale lo mismo.
3. **El ensayo sigue solo.** Quien lanza la red apaga sus servidores. Si sin ellos se para, la moneda no nace.
4. **Nace la moneda con esos nueve.** Cada uno ha aceptado con su firma, y su llave solo la tiene él. Si alguno no aparece, entra el siguiente de la lista. Antes de empezar, el programa mira que los nueve hayan dado señal. Si falta alguno, esa red no se usa y se crea otra.

Los primeros pagos llegan unos 40 días después.

## Órdenes

Quien quiera un puesto, en su servidor:

    red silla presentarse --regla regla.json --servir
    red silla aceptar --nacimiento nacimiento.json          si ha salido en el sorteo, o de suplente
    red servidor --cartera CARPETA --red red.json --responsable "Tu nombre"

Antes de la última, pon 0,001 ETH en la cartera de tu puesto, en Arbitrum One. Publicar pagos, y parar uno falso, cuesta una comisión pequeña.

Cualquiera, para hacer o repetir el sorteo: `red silla sorteo --regla regla.json --candidaturas … --carreras …`. Y para crear los contratos con los que han aceptado: `red desplegar --aceptan CARPETA …`. Quien los crea paga la comisión y no se queda con ningún permiso.

## Lo que no arregla

- **Nadie puede saber si dos cuentas son de la misma persona.** Quien haga tres de cada diez partes del trabajo tiene una posibilidad entre dos de llevarse tres puestos, que bastan para frenar los pagos. Con la mitad del trabajo, una entre cuatro de llevarse seis.
- **Las reglas las escribe quien lanza la red.** Dice qué cuentas son suyas y las deja fuera. Nadie puede comprobar que no use otras.
- **Al nacer es cuando más fácil es hacerse con los puestos.** Con poca gente, unas pocas tarjetas alquiladas son mucho. Pedir tres semanas distintas lo encarece, pero no lo impide.
- **Hacen falta nueve personas de verdad.** Si antes del primer pago desaparecen cuatro, esa moneda se queda parada y hay que crear otra.
- **Tener un puesto es una responsabilidad.** Quien lo lleva firma pagos. Conviene que cada uno pregunte qué obligaciones tiene en su país.
- **La empresa conserva dos cosas, que están en el contrato:** el 10 % de las monedas, bloqueado un año, y poder adelantar una vez el día en que se pueden enviar. También siguen siendo suyas la cuenta de GitHub y la página.
