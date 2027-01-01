# Montar tu propia puerta

Una puerta es un servidor de entrada. Reparte trabajos y preguntas cerradas. Si quien contesta espera en otra, le pasa la pregunta cerrada a esa: así quien
contesta no sabe desde dónde se la hacen. No puede cambiar los pagos. No hay que pedir permiso.

Las preguntas te llegan cerradas y no tienes la clave. Pero tu puerta también enseña la página web, y quien la cambiara
podría leer lo que la gente escribe en ella. Por eso la página dice quién lleva la puerta antes de la primera pregunta.

1. Necesitas un servidor con Linux y los puertos 80 y 443 abiertos. Según lo que vaya a hacer:

   | Qué hace | Memoria | Disco libre | Además |
   |---|---|---|---|
   | Solo la puerta | 1 GB, mejor 2 | 10 GB, mejor 50 | |
   | También alguno de los nueve puestos | 1 GB, mejor 2 | 25 GB, mejor 50 | |
   | También una mesa, donde se enseña a la IA: quince equipos | 4 GB | 100 GB | el puerto 8080 |
   | Lo mismo con cincuenta equipos | 4 GB | 200 GB | y 100 Mb/s de subida |
   | Lo mismo con doscientos | 8 GB | 700 GB | y 500 Mb/s de subida |

   No hay que elegirlo: el servidor mira lo que tiene. Si lleva un puesto y puede con una mesa, abre carreras cuando le toca y copia las de los demás
   ([poner-una-mesa.md](poner-una-mesa.md)). Si no puede, lo dice, guarda solo los registros con los que se paga, y sus turnos para abrir carreras pasan a los demás.
   Con 1 GB, esos registros los puede comprobar mientras no pasen de unos 60 equipos entregando en cada paso (calculado). Las mesas son lo que más falta hace para que la
   red siga sin nosotros: [de dónde salen estos números](limites.md).
2. Descarga el programa y arráncalo:

   ```bash
   sudo ./red servidor --puerta --datos /var/lib/red
   ```

   Añade `--responsable "Tu nombre o el de tu entidad"`. Si no, la página dirá que no se sabe quién la lleva.
3. El programa pide solo un certificado para tu dirección y empieza a funcionar. Si no se lo dan, lo dice en su registro y en `http://` tu dirección, y lo vuelve a pedir él solo,
   como mucho cada hora. Casi siempre es que el puerto 80 no está abierto para todo el mundo.
4. Se presenta sola a las puertas que conoce, y ellas se lo dicen a quien pregunta y a quien contesta. Si no contesta ninguna
   de las que trae el programa, dile una: `--otras-puertas https://puerta.ejemplo`.
   La dirección tiene que acabar en el nombre: `https://puerta.ejemplo`, sin carpetas detrás. De un mismo servidor, o de las 256
   direcciones que comparten su red, cada puerta recuerda tres como mucho: a las demás se las encuentra por el paso 5.
   No le pongas otro servidor delante (nginx, Cloudflare…): tu puerta vería a todo el mundo como una sola conexión, y los topes que
   frenan a quien molesta dejarían fuera a casi todos.
5. **No te saltes este paso:** apúntala en el contrato `Registro`. Añade a la orden del paso 2 `--anunciar puerta.tu-dominio.example`. Es lo único que
   encuentra quien acaba de instalar el programa si un día se apagan a la vez todas las puertas que trae. Lo vimos al apagar las
   nuestras: hasta que las de fuera se apuntaron, nadie nuevo podía entrar. Cuesta una comisión pequeña de la cadena, y otra cada
   dos meses al renovarlo. La paga la cartera de servicio de tu puerta, que necesita un poco de ETH en Arbitrum One. Su dirección la enseña
   `sudo ./red claves --datos /var/lib/red`, donde pone «servicio».

Por tu puerta puede contestar cualquiera que se anuncie con su firma. Tu puerta
enseña esos anuncios y los copia de otras. Puede callarse uno, pero no inventarlo ni cambiarlo: quien pregunta comprueba la
firma. Quien acaba de llegar tiene menos sitio, y llenar la lista pide ordenadores en cientos de redes distintas. No tienes que decidir quién entra. Si
quieres que tu servidor también conteste, mira [contestar.md](contestar.md): pide mucha más memoria.

Tu puerta también dice dónde hay mesas, a quien quiere [enseñar a la IA](ensenar.md). Las mesas se apuntan solas, igual que quien contesta.

Todo lo que carga la página sale de tu puerta, y los datos se los pregunta primero a ella. Con ella sola funciona. A las puertas que trae
el programa, que en la red de verdad serán las de los nueve puestos, solo les pregunta mientras la tuya diga que contestan. También lee la cadena por sus accesos públicos, que son
de otras empresas. Si un día los cierran, o quieres usar los tuyos, arranca tu servidor con la variable `RED_ACCESOS` y sus direcciones separadas por comas: tres o más, de sitios distintos,
porque solo vale lo que digan igual más de la mitad. No salen de tu servidor, así que pueden llevar tu clave.

Tu puerta guarda sola la última versión del programa que aprueben los nueve puestos y la da a quien la pida. También la que esté en sus siete días de
aviso. Cada una ocupa unos 200 MB, y entre todas nunca pasan de 2 GB. Si prefieres decir tú qué se puede bajar en ella, pon tu `descargas.json` en la
carpeta de datos. Tu servidor te avisa en su registro cuando hay una versión más nueva que la suya ([cómo bajarla](publicar-una-version.md)).

También guarda los registros de lo que se enseña a la IA hasta que se cobra, unas siete semanas. Sin ellos no se puede pagar a quien enseñó. Los tienen los nueve puestos, pero si
desaparecieran todos a la vez, quien ocupara su sitio los sacaría de puertas como la tuya. Cada equipo que no pare ocupa unos 2,5 GB. Hace bajar 0,36 GB a la semana, y subir otro tanto por
cada puerta que los copie de la tuya. Usa como mucho la mitad del disco que haya libre al arrancar, o la cuarta parte si tu servidor también contesta, y si no cabe todo guarda lo más viejo,
que es lo primero que se paga. Para cambiarlo, `--registros 20GB`; para no guardar ninguno, `--registros no`. Si pones carteras para pedir un puesto (`--pedir-sillas`), baja además el programa con el que se comprueban: 120 MB, que ocupan 500.

También guarda y da, sin que hagas nada, lo que aprende la IA (hasta 2 GB) la nota de cada semana con su examen (hasta 0,5 GB), las IA que propone la gente y los [cuadernos](otra-ia.md) (hasta 0,3 GB). Son de todos: si se
perdiera el sitio donde se publicaron, la red los sacaría de puertas como la tuya para cerrar las cuentas y seguir enseñando.

Tú verás direcciones de internet y horas de conexión. Si guardas esos datos, la ley te hace responsable de ellos.
