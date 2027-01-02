# Cómo nace la red sin que mande nadie

Nueve puestos aprueban los pagos, las notas de la IA y las versiones del programa. Hacen falta seis para aprobar y bastan tres para parar. Si fueran de quien hizo la red, mandaría esa persona. Por eso no los elige nadie: **salen de un sorteo público.**

*La red todavía no está abierta. Esto dice cómo nacerá.* Lo ensayamos tres veces el 31 de diciembre de 2026, con servidores de verdad en unos diez países y una cadena de mentira. Los que se presentaban éramos nosotros, y las llaves de los nueve puestos también eran nuestras.
La primera vez faltó uno de los nueve y entró el suplente; esa red la paramos antes de que llegara a pagar. Las otras dos siguieron, y pagaron, sin el servidor de la cuenta que las creó.

## Los cuatro pasos

1. **Un ensayo público, con monedas que no valen nada.** Dura unas cuatro semanas. Empieza en un servidor de quien lanza la red, que lleva los nueve puestos. La gente enseña a la IA y enciende los suyos. Cada día de verdad cuenta como una
   semana de la red. Durante los primeros catorce días se apunta quién trabaja, y esos nueve puestos no se le dan a nadie: quien tuviera uno podría llenar un día de cuentas suyas y ponerse él la nota. Después pasan a gente de fuera, uno al día como
   mucho: así se ve si saben llevarlos.
2. **El sorteo.** Entra quien cumpla las reglas, que se publican antes de empezar:
   - ha enseñado a la IA, con trabajo comprobado, en varias semanas de la red con nota. En el ensayo serán siete días distintos. Un día sin nota se paga, pero no cuenta. Tampoco uno en el que se apagó la mesa y la siguió otra a la que no votó la gente;
   - tiene un servidor encendido que contesta;
   - tiene un ordenador voluntario que ha repasado bien el trabajo de otros. Uno muy lento casi no puede: hacen falta unos 6 trozos de palabra por segundo ([por qué](limites.md#comprobaciones));
   - no es una de las cuentas de la empresa que hizo el programa.

   Cuanto más trabajo comprobado, más papeletas. El azar es un número público que sale después de cerrar la lista. Cualquiera puede repetir el sorteo en su ordenador y le sale lo mismo.
3. **El ensayo sigue solo.** Quien lanza la red apaga su servidor. Si sin él se para, la moneda no nace.
4. **Nace la moneda con esos nueve.** Cada uno ha aceptado con su firma, y su llave solo la tiene él. Si alguno no aparece, entra el siguiente de la lista. Antes de empezar, el programa mira que los nueve hayan dado señal. Si falta alguno, esa red no se usa y se crea otra.

Los primeros pagos llegan unos 40 días después.

## Cómo conseguir un puesto

*Las órdenes son las de la carpeta descargada en Linux. Con el paquete `.deb` se escribe `colmena` en lugar de `./red` ([y en otros sistemas](../README.md#cómo-se-escribe-una-orden)).*

**Todo se hace con una sola cartera.** El sorteo suma lo que ha hecho cada cuenta. Si enseñas con una y repasas con otra, ninguna de las dos entra. Hacen falta tres cosas, en los ordenadores que quieras:

| Qué hace | Dónde | Cómo llevas ahí la cartera |
|---|---|---|
| Enseña, siete días distintos o más que tengan nota | Linux y una tarjeta de 16 GB, o de 24 si la IA es la grande ([cómo](ensenar.md)) | Nace aquí: apunta sus 12 palabras en papel |
| Repasa el trabajo de otros | Un ordenador que pueda con la IA, encendido antes del sexto día | En el programa, «Recuperar con mis 12 palabras» |
| Lleva una puerta y, si te toca, el puesto | Un servidor siempre encendido, con los puertos 80, 443 y 8080 abiertos | La primera orden de aquí abajo |

**1. El servidor.** Con 2 GB de memoria y 50 GB de disco vale. Mejor 4 GB y 100: así abre también carreras, y cuantos más puestos las abran, menos puede uno que haga trampas.

```bash
sudo ./red cartera crear --recuperar --sin-contrasena --datos /var/lib/red
sudo ./red servicio poner servidor --pedir-sillas --cartera /var/lib/red --responsable "Tu nombre" --pais ES
```

La primera pide tus 12 palabras. Va sin contraseña porque un servicio no puede escribirla: quien entre en ese servidor podría usar tu cartera. No guardes en ella nada más.

**2. Preséntate,** en ese mismo servidor, con las reglas que se habrán publicado (`regla.json`):

```bash
sudo ./red silla presentarse --regla regla.json --datos /var/lib/red
```

Dice con qué cuenta te presentas, en qué dirección se ve tu candidatura y cuándo se cierra. No hace falta reiniciar nada: la enseña el servidor que ya tienes encendido.

**3. Apúntate en la lista pública.** La dirección está en las reglas y la repite la orden anterior. Escribe ahí la de tu servidor. El sorteo mira los servidores de esa lista. Como la ve cualquiera, si se deja a alguien fuera se nota, y el programa dice
de cada uno por qué no entra.

**4. Mira si has salido.** El sorteo lo repite quien quiera, con una copia de este repositorio y la carpeta que se publica: `python3 pruebas/sorteo2.py sorteo`. Si te toca, o si eres suplente, lo aceptas en tu servidor:

```bash
sudo ./red silla aceptar --nacimiento nacimiento.json --datos /var/lib/red
```

**5. Cuando se cree la red,** pon 0,001 ETH de Arbitrum One en tu cartera: publicar pagos, y parar uno falso, cuesta una comisión pequeña. Y cambia el servidor a la red nueva, con los dos ficheros que se publicarán:

```bash
sudo ./red servicio poner servidor --red red.json --ficheros ficheros --cartera /var/lib/red --responsable "Tu nombre" --pais ES
```

Déjalo encendido todo el tiempo, desde que te presentas. Se mira que conteste al cerrar la lista y al crear la red. Si falta, entra el siguiente. Para ver si sigue: `sudo ./red servicio ver`.

### Llevar un puesto ya en el ensayo

Los puestos del ensayo no dan nada en la red de verdad, pero sirven para aprender a llevarlos. Se dan cuando se cierra la lista, por orden de llegada a ella, a quien ya haya cobrado. Con 0,001 ETH de Arbitrum One en tu cartera:

```bash
sudo ./red silla aceptar --datos /var/lib/red
```

Al día siguiente, tu servidor lo abre solo. Desde entonces también te tocará firmar: para dar los últimos puestos hacen falta firmas de quienes ya tienen uno. Te llegará un fichero, y lo firmas así, después de leer lo que dice que hará:

```bash
sudo ./red silla accion firmar puesto-5.json --datos /var/lib/red
```

## Lo que no arregla

- **Nadie puede saber si dos cuentas son de la misma persona.** Quien haga tres de cada diez partes del trabajo tiene una posibilidad entre dos de llevarse tres puestos, que bastan para frenar los pagos. Con la mitad del trabajo, una entre cuatro de llevarse seis.
- **Las reglas las escribe quien lanza la red.** Dice qué cuentas son suyas y las deja fuera. Nadie puede comprobar que no use otras, y mientras se apunta quién trabaja lleva además los nueve puestos del ensayo. Sí se puede comprobar que no ha dejado fuera a nadie que estuviera en la lista pública.
- **Al nacer es cuando más fácil es hacerse con los puestos.** Con poca gente, unas pocas tarjetas alquiladas son mucho. Pedir siete días distintos lo encarece, pero no lo impide.
- **Hacen falta nueve personas de verdad.** Si antes del primer pago desaparecen cuatro, esa moneda se queda parada y hay que crear otra.
- **Tener un puesto es una responsabilidad.** Quien lo lleva firma pagos. Conviene que cada uno pregunte qué obligaciones tiene en su país.
- **La empresa conserva dos cosas, que están en el contrato:** el 10 % de las monedas, bloqueado un año, y poder adelantar una vez el día en que se pueden enviar. También siguen siendo suyas la cuenta de GitHub y la página.
