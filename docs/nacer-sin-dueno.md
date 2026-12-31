# Cómo nace la red sin que mande nadie

Nueve puestos aprueban los pagos, las notas de la IA y las versiones del programa. Hacen falta seis para aprobar y bastan tres para parar. Si fueran de quien hizo la red, mandaría esa persona. Por eso no los elige nadie: **salen de un sorteo público.**

*La red todavía no está abierta. Esto dice cómo nacerá.*

## Los tres pasos

1. **Un ensayo público, con monedas que no valen nada.** Dura varias semanas. La gente enseña a la IA y enciende sus servidores.
2. **El sorteo.** Entra quien cumpla las reglas, que se publican antes de empezar:
   - ha enseñado a la IA, con trabajo comprobado, en tres semanas distintas o más;
   - tiene un servidor encendido que contesta;
   - tiene un ordenador voluntario que ha repasado bien el trabajo de otros;
   - no es una de las cuentas de la empresa que hizo el programa.

   Cuanto más trabajo comprobado, más papeletas. El azar es un número público que sale después de cerrar la lista. Cualquiera puede repetir el sorteo en su ordenador y le sale lo mismo.
3. **Nace la moneda con esos nueve.** Cada uno acepta con su firma, y su llave solo la tiene él. Si alguno no aparece, entra el siguiente de la lista. Antes de empezar, el programa mira que los nueve hayan dado señal. Si falta alguno, esa red no se usa y se crea otra.

Los primeros pagos llegan unos 40 días después.

## Órdenes

Quien quiera un puesto, en su servidor:

    red silla presentarse --regla regla.json --servir
    red silla aceptar --nacimiento nacimiento.json          si ha salido en el sorteo
    red servidor --cartera CARPETA --red red.json

Cualquiera, para hacer o repetir el sorteo: `red silla sorteo --regla regla.json --candidaturas … --carreras …`. Y para crear los contratos con los que han aceptado: `red desplegar --aceptan CARPETA …`. Quien los crea paga la comisión y no se queda con ningún permiso.

## Lo que no arregla

- **Nadie puede saber si dos cuentas son de la misma persona.** Quien haga tres de cada diez partes del trabajo tiene una posibilidad entre dos de llevarse tres puestos, que bastan para frenar los pagos. Con la mitad del trabajo, una entre cuatro de llevarse seis.
- **Al nacer es cuando más barato sale.** Con poca gente, unas pocas tarjetas alquiladas son mucho. Pedir tres semanas distintas lo encarece, pero no lo impide.
- **Hacen falta nueve personas de verdad.** Si antes del primer pago desaparecen cuatro, esa moneda se queda parada y hay que crear otra.
- **Tener un puesto es una responsabilidad.** Quien lo lleva firma pagos. Conviene que cada uno pregunte qué obligaciones tiene en su país.
- **La empresa conserva dos cosas, que están en el contrato:** el 10 % de las monedas, bloqueado un año, y poder adelantar una vez el día en que se pueden enviar.
