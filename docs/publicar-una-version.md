# Publicar una versión del programa sin nosotros

Una versión nueva la aprueban 6 de los nueve puestos, con 7 días de aviso. En ese tiempo 3 puestos pueden pararla. No hace falta nada de quien
lanzó la red: ni claves, ni cuenta, ni servidor. El programa nunca instala nada sin que lo pulses, y tampoco vuelve a una más vieja.

El programa de la red de verdad no lleva ninguna clave que valga sola. Quien construya el suyo puede poner tres propias en
`herramientas/versiones.json`: entonces ofrece también las versiones que firmen 2 de las 3, y dice siempre quién responde de cada una.

## Proponer una

Lo puede hacer cualquiera, sin tener un puesto. Hace falta un ordenador con Linux y algo de dinero para la comisión de la cadena. El código está en
GitHub y viaja también con cada versión aprobada, así que lo tiene cualquier puerta: `red versiones --bajar CARPETA --codigo`.

Guarda tus llaves y tus datos fuera de la carpeta del código. Todo lo que se publica lo copian las puertas, y ya no se puede retirar. Por eso solo
viajan los ficheros de una lista: los que conoce git o, si no usas git, los de `FICHEROS.txt`. Si hay alguno más, la construcción para y dice
cuál es. Si es un fichero nuevo del programa, añádelo con `git add` o apúntalo en `FICHEROS.txt`.

1. Pon en `herramientas/versiones.json` un correo tuyo. Deja `claves` y `fuentes` vacías: quien instale tu versión solo hará caso a los puestos.
2. Constrúyela y escribe su ficha, que lleva la huella (sha256) de cada paquete y la del código con el que se ha hecho:

   ```bash
   herramientas/construir.sh --version 0.3.0
   go run ./herramientas/paquete publicar -url https://red.ejemplo/0.3.0 -notas "Qué cambia, en una frase" dist
   ```

   Si has cambiado algo de la página, constrúyela antes con la red dentro: `(cd web && npm ci && npm run publicar)`.

   En Linux salen los paquetes de Linux y de Mac. **Los de Windows necesitan además un ordenador con Windows**, con Go, Visual Studio (de ahí salen
   tres bibliotecas de Microsoft) e Inno Setup 6. Copia allí el código y la carpeta `dist` y ejecuta
   `instaladores\windows\construir.ps1 -Dist dist`: deja el `.zip` y el instalador en la misma carpeta. Después, `publicar` otra vez. Si falta algún
   sistema, `publicar` lo dice: quien lo tenga se queda en la versión de antes.
3. Publica la carpeta `dist` en esa dirección. Vale cualquier sitio con https, también tu propia puerta (`red servidor --web CARPETA`). No cambies
   después ningún fichero: cada puesto baja lo publicado y, si no es lo que dice la ficha, no firma.
4. Redacta la decisión y pasa el fichero a quien tenga un puesto:

   ```bash
   red silla accion redactar version --ficha dist/version.json --direccion https://red.ejemplo/0.3.0/version.json --motivo "Por qué"
   ```

5. Cuando firmen seis, la anuncia cualquiera: `red silla accion enviar accion-version.json`. Siete días después la aprueban solos los servidores que
   la firmaron, o quien quiera, con `red silla accion ejecutar`.

## Si tienes un puesto

Las huellas dicen qué se va a instalar, no qué hace. Para saberlo, baja el código que lleva la propia versión, mira qué cambia, constrúyela tú y
compara:

```bash
tar -xzf red-0.3.0-codigo.tar.gz && cd red-0.3.0-codigo
herramientas/construir.sh --version 0.3.0
red silla accion firmar ../accion-version.json --construida dist
```

Sale igual byte a byte, también desde ese fichero y sin el repositorio, con la versión de Go que pide `go.mod`. Antes de firmar, el programa baja todo
lo publicado y mira que sea lo que dice la ficha: son unos 200 MB. No firma si:

- algún paquete no sale igual que el tuyo, o falta por comparar alguno de un sistema que sí has construido;
- lo publicado no es lo que dice la ficha, o no trae el código;
- el número no es más alto que el de la anterior, o salta tanto que no quedarían números para las siguientes;
- pide una versión mínima y deja sin paquete a un sistema que sí lo tenía;
- no aparece la ficha de la anterior y no se puede comparar. Apunta entonces una puerta que la tenga (`red puertas añadir https://…`). Si se ha
  perdido en todas partes y sabes que el número es más alto, añade `--sin-anterior`.

**Lee la lista «SIN COMPARAR».** Son los paquetes que no has construido tú: pueden llevar cualquier cosa. En un Linux es normal que salgan los de
Windows, y por eso alguno de los seis que firman debería tener un Windows. El instalador (`.exe`) lo termina otro programa y puede no salir igual
que el tuyo: compara el `.zip` y firma con `--sin-comparar red-0.3.0-windows-x64.exe` solo si sabes quién lo hizo.

Para parar una que no te convence: `red silla accion vetar accion-version.json`.

## Si llevas una puerta

No tienes que hacer nada. Durante los siete días de aviso tu puerta baja sola la ficha y los paquetes, y los da a quien los pida. Cuando sale otra,
borra la anterior; las que paran los puestos, también. Desde entonces da igual que desaparezca el sitio donde se publicó, y tu página la ofrece en
«Ayudar». Tu página nunca cambia a una más vieja que la que ya daba.

Si tu servidor lleva además un puesto y en esos siete días su puerta no ha conseguido la versión entera, no hace la aprobación y te lo dice: puede
que nadie pueda instalarla. Lo mejor entonces es pararla.

## Verla y bajarla sin ventana

```bash
red versiones                     # cuáles hay y quién responde de cada una
red versiones --bajar CARPETA     # deja aquí el paquete de este ordenador, comprobado. No instala nada
red versiones --bajar CARPETA --codigo   # el código con el que se ha hecho
```

Si ya no contesta ninguna puerta de las que trae el programa, busca las que estén anunciadas en el contrato `Registro`. También puedes decirle una:
`--puerta https://…`.
