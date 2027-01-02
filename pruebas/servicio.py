#!/usr/bin/env python3
"""Un servidor que sigue encendido al cerrar la ventana y al reiniciar: «red servicio» con un systemd de verdad.

 0. En un disco donde ya hay cosas de otros, o en una carpeta del sistema, no toca nada y dice cuál usar. Tampoco las demás órdenes con sudo.
 1. Ana baja el programa a su carpeta y lo deja puesto con «sudo red servicio poner servidor …». Corre con un usuario sin permisos, abre el puerto 80 y no ve la carpeta de Ana ni puede escribir fuera de la suya.
 2. Si el programa se cae, vuelve solo. Con una opción mal escrita, o con el puerto ocupado, se dice y sigue el que había.
 3. Lo mismo con quien contesta preguntas y con una mesa. La cartera nace con el aviso de las 12 palabras, y el servicio la puede abrir.
 4. La candidatura a un puesto se enseña sola, y cuando se pone el servidor pasa a enseñarla él.
 5. Quien cierra la terminal con «red nodo» en marcha no lo corta de golpe: entrega y sale.
 6. Con --despues, tras reiniciar la máquina: todo ha vuelto solo. Y al quitarlo no queda nada encendido, pero sí los datos.

De mentira: la cadena (anvil), el azar y la IA. De verdad: systemd, el usuario, sus permisos, los puertos y el programa.

SOLO para una máquina que se pueda tirar, con systemd y con permiso de administrador: crea usuarios y servicios.
  sudo DESECHABLE=si python3 pruebas/servicio.py --red PROGRAMA [--despues]        el programa, hecho con -tags pruebas; dos minutos
"""
import argparse, fcntl, json, os, pathlib, pwd, re, shutil, signal, subprocess, sys, termios, time

sys.dont_write_bytecode = True
RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(RAIZ / "pruebas"))
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402

D, ANA, DATOS = pathlib.Path("/var/lib/prueba-servicio"), pathlib.Path("/home/ana"), pathlib.Path("/var/lib/red")
ENTRA = "127.0.0.1:80"
PROTEGE = "NoNewPrivileges ProtectSystem ProtectHome PrivateTmp ProtectKernelTunables ProtectKernelModules ProtectControlGroups RestrictSUIDSGID LockPersonality".split()


def sale(*o, **k):
    x = subprocess.run([str(y) for y in o], capture_output=True, text=True, timeout=400, **k)
    return x.returncode, x.stdout + x.stderr


def red(*o, **k): return sale(ANA / "red-0.1.0/red", *o, cwd=ANA, **({"env": os.environ | {"SUDO_USER": "ana"}} | k))


def vive(entra=ENTRA):
    try:
        return r.get(f"http://{entra}/v1/salud") == b"ok"
    except OSError:
        return False


def pid(n): return int(sale("systemctl", "show", f"red-{n}", "--property=MainPID", "--value")[1] or 0)


def espera(que, f, plazo=60):
    fin = time.time() + plazo
    while time.time() < fin:
        if x := f():
            return x
        time.sleep(.5)
    return None


def paso(que, bien, detalle=""): return r.paso(que, bien, "", str(detalle)[-900:])


def dentro(p, *o):
    """Lo que puede hacer el servicio: en su mismo sitio y con su mismo usuario."""
    u = pwd.getpwnam("red")
    return sale("nsenter", "-t", p, "-m", "-r", "-w", "--", "setpriv", f"--reuid={u.pw_uid}", f"--regid={u.pw_gid}", "--clear-groups", *o)


def en_terminal(orden, listo, **k):
    """Abre una terminal de verdad, lanza algo en ella, espera a leer una cosa y cierra la ventana. Devuelve con qué código acaba: negativo, si lo ha cortado la señal."""
    amo, suya = os.openpty()
    def suyo():
        os.setsid()
        fcntl.ioctl(0, termios.TIOCSCTTY, 0)
    p = subprocess.Popen([str(x) for x in orden], stdin=suya, stdout=suya, stderr=suya, preexec_fn=suyo, close_fds=True, **k)
    os.close(suya)
    dicho, fin = b"", time.time() + 90
    while time.time() < fin and not re.search(listo, dicho):
        try:
            dicho += os.read(amo, 65536)
        except OSError:
            break
    visto = bool(re.search(listo, dicho))
    os.close(amo)  # aquí se cierra la ventana
    try:
        return visto, p.wait(150), dicho.decode(errors="replace")
    except subprocess.TimeoutExpired:
        p.kill()
        return visto, None, dicho.decode(errors="replace")


def prepara(prog):
    """Ana, su descarga, una cadena local y una red de prueba cuyos nueve puestos lleva el servidor que se va a poner."""
    D.mkdir(parents=True)
    subprocess.run(["useradd", "-m", "-s", "/bin/bash", "ana"], check=False)
    (ANA / "red-0.1.0").mkdir(parents=True, exist_ok=True)
    shutil.copy(prog, ANA / "red-0.1.0/red")
    shutil.copy(r.ANVIL, D / "anvil")
    pathlib.Path("/etc/systemd/system/prueba-cadena.service").write_text(
        f"[Service]\nExecStart={D}/anvil --port 8545 --chain-id 42161 --block-time 1 --silent --state {D}/cadena.json --state-interval 5\n[Install]\nWantedBy=multi-user.target\n")
    sale("systemctl", "daemon-reload"), sale("systemctl", "enable", "--now", "prueba-cadena")
    r.RPC = "http://127.0.0.1:8545"
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    # Las claves del servidor se crean con sudo, como cuando se mira qué dirección hay que llenar: después las tiene que poder leer el servicio.
    publicas = json.loads(sale(prog, "claves", "--id", "a", "--datos", DATOS, "--puestos", "0,1,2,3,4,5,6,7,8")[1])
    r.rpc("anvil_setBalance", publicas["servicio"], hex(10**18))
    _, fred = se.red_de_empresa(D, prog, {"a": {"url": f"http://{ENTRA}", "publicas": publicas, "pais": "ES"}})
    shutil.copy(fred, ANA / "red.json")
    shutil.copytree(D / "ficheros", ANA / "ficheros", dirs_exist_ok=True)
    ahora = int(time.time())
    (ANA / "regla.json").write_text(json.dumps({"v": 1, "perfil": "local", "desde": ahora - 28, "corte": ahora + 3000, "dia": 1, "semanas": 3, "abren": [], "excluidas": [], "azar": "falso:servicio"}))
    (ANA / "prueba.json").write_text(json.dumps({"Python": sys.executable}))
    sale("chown", "-R", "ana:ana", ANA), ANA.chmod(0o750)


def duenos(d):
    return {str(p): (os.lstat(p).st_uid, os.lstat(p).st_gid) for p in [d, *d.rglob("*")]}


def lo_de_otros(pon):
    """Poner un servicio en un disco que ya se usa: la base de datos y las fotos siguen siendo de quien eran."""
    disco, ana = pathlib.Path("/mnt/disco"), pwd.getpwnam("ana").pw_uid
    for n, de in (("postgres", 105), ("fotos-de-ana", ana), ("copias", 0)):
        (disco / n).mkdir(parents=True), (disco / n / "algo").write_text("de otro"), os.chown(disco / n, de, de), os.chown(disco / n / "algo", de, de)
    time.sleep(1)
    estaba = duenos(disco)
    nada = lambda: duenos(disco) == estaba and sale("id", "red")[0] != 0 and not any(pathlib.Path(x).exists() for x in ("/etc/red", "/opt/red", "/etc/systemd/system/red-servidor.service"))
    c, x = red(*pon, "--datos", disco)
    paso("en un disco con cosas de otros no toca nada, y dice qué carpeta usar", c == 1 and "ya tiene cosas de otros («copias»)" in x and "/mnt/disco/red" in x and nada(), x)
    print("        dice:", x.strip())
    enlace = pathlib.Path("/mnt/enlace")
    enlace.symlink_to("/etc")
    malas = ["", "/", "/mnt", "/etc", "/var/lib", "/usr/local/red", "/home/ana/red", enlace, enlace / "red"]
    dice, etc = [red(*pon, "--datos", m) for m in malas], os.stat("/etc").st_uid
    paso("ni en una carpeta del sistema, ni por un enlace, ni en una sin nombre", all(c != 0 and "Puesto." not in x for c, x in dice) and nada() and etc == 0 and not pathlib.Path("/etc/red").exists(), list(zip(malas, dice)))
    enlace.unlink()
    os.chown(disco, ana, ana)
    estaba = duenos(disco)
    c, x = red("cartera", "crear", "--sin-contrasena", "--datos", disco)
    (disco / "cartera.json").exists() and estaba.update({str(disco / "cartera.json"): (ana, ana)})
    paso("otra orden con sudo deja lo que escribe a nombre del dueño de la carpeta, y lo demás como estaba", c == 0 and duenos(disco) == estaba and len(estaba) == 8, (x, duenos(disco)))
    os.chown(disco, 0, 0)
    c, x = red(*pon, "--datos", disco / "red")
    estaba[str(disco)] = (0, 0)
    sin = lambda: {k: v for k, v in duenos(disco).items() if not k.startswith(f"{disco}/red")}
    paso("en la que propone sí, y solo cambia esa", c == 0 and vive() and sin() == estaba and not sale("find", disco / "red", "!", "-user", "red")[1], x)
    (disco / "red/de-root").write_text("de otro")
    time.sleep(1)
    c, x = red(*pon, "--datos", disco / "red")
    paso("si después alguien guarda ahí algo suyo, al repetir la orden tampoco se toca, y el servicio sigue", c == 1 and "«de-root»" in x and os.stat(disco / "red/de-root").st_uid == 0 and vive(), x)
    c, x = red("servicio", "quitar", "servidor")
    paso("y al quitarlo, tampoco", c == 0 and sin() == estaba and os.stat(disco / "red/de-root").st_uid == 0 and not vive(), x)
    (disco / "red/de-root").unlink()
    llaves = (disco / "red/claves.json").read_bytes()
    sale("chown", "-R", "5555:5555", disco / "red")  # así llega una carpeta traída de otro ordenador: allí «red» tenía otro número
    c, x = red(*pon, "--datos", disco / "red")
    orden = re.search(r"sudo (chown -R root:root \S+)", x)
    y = sale(*orden[1].split()) if orden else (1, "")
    c2, x2 = red(*pon, "--datos", disco / "red")
    paso("una carpeta traída de otro ordenador no la toca, pero dice cómo dársela, y con eso arranca con sus llaves", c == 1 and y[0] == 0 and c2 == 0 and vive() and (disco / "red/claves.json").read_bytes() == llaves and sin() == estaba, x + x2)
    red("servicio", "quitar", "servidor")
    sale("userdel", "red"), [shutil.rmtree(x) for x in (disco, "/etc/red", "/opt/red") if os.path.exists(x)]


def primera(prog):
    prepara(prog)
    quien = 'Ana «la del taller», 100 % $HOME "sí"'
    pon = ["servicio", "poner", "servidor", "--red", "red.json", "--ficheros", "ficheros", "--escucha", ENTRA, "--responsable", quien]
    c, x = sale("setpriv", "--reuid=ana", "--regid=ana", "--clear-groups", ANA / "red-0.1.0/red", *pon, cwd=ANA)
    paso("sin sudo no deja nada puesto, y lo dice", c == 1 and "sudo" in x, x)
    c, x = red("servicio", "ver")
    paso("sin nada puesto, «ver» dice cómo se pone", c == 0 and "servicio --help" in x, x)
    lo_de_otros(pon)

    c, x = red(*pon)
    if not paso("«servicio poner servidor» lo deja encendido", c == 0 and "Puesto." in x and vive(), x + sale("journalctl", "-u", "red-servidor", "-n", "20", "--no-pager")[1]):
        return
    p = pid("servidor")
    e = dict(l.split(":\t", 1) for l in pathlib.Path(f"/proc/{p}/status").read_text().splitlines() if ":\t" in l)
    paso("no corre como administrador: usuario «red», y su único permiso es abrir puertos bajos", pwd.getpwuid(int(e["Uid"].split()[0])).pw_name == "red" and int(e["CapEff"], 16) == 1 << 10 and e["NoNewPrivs"] == "1", e)
    v = dict(l.split("=", 1) for l in sale("systemctl", "show", "red-servidor", "--property=" + ",".join(PROTEGE))[1].splitlines())
    paso("lleva puestas las protecciones", all(v.get(k) in ("yes", "strict") for k in PROTEGE), v)
    no = [dentro(p, *o)[0] for o in (["ls", ANA / "red.json"], ["touch", "/etc/red/x"], ["touch", "/opt/red/x"], ["cat", "/root/.bashrc"])]
    paso("no ve la carpeta de Ana ni escribe fuera de la suya; en la suya, sí", all(no) and dentro(p, "touch", DATOS / "x")[0] == 0, no)
    paso("lo que se creó con sudo es ya suyo", not sale("find", DATOS, "!", "-user", "red")[1], sale("find", DATOS, "!", "-user", "red")[1])
    est = json.loads(r.get(f"http://{ENTRA}/v1/estado"))
    paso("los nombres raros llegan enteros: comillas, tildes, % y $", est["puerta"]["responsable"] == quien, est["puerta"])
    paso("y abre sus nueve puestos", espera("", lambda: all(y["en_linea"] for y in json.loads(r.get(f"http://{ENTRA}/v1/estado"))["puestos"]), 60), est["puestos"])
    c, x = red("servicio", "ver")
    paso("«servicio ver» dice desde cuándo, y qué hay que escribir para cambiarlo y quitarlo", c == 0 and "en marcha desde el" in x and "Vuelve con el ordenador" in x and "servicio poner servidor" in x and "servicio quitar servidor" in x, x)

    os.kill(p, 9)
    paso("si se cae, vuelve solo", espera("", lambda: pid("servidor") not in (0, p) and vive(), 60), sale("systemctl", "status", "red-servidor")[1])
    p = pid("servidor")
    c, x = red(*pon, "--esto-no-existe")
    paso("con una opción mal escrita lo dice y deja el que había", c == 1 and "no existe la opción" in x and "el que había" in x and vive() and "esto-no-existe" not in sale("systemctl", "cat", "red-servidor")[1], x)
    estorbo = subprocess.Popen([sys.executable, "-m", "http.server", "81", "--bind", "127.0.0.1"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    time.sleep(1)
    c, x = red(*pon[:-4], "--escucha", "127.0.0.1:81", *pon[-2:])
    estorbo.kill()
    paso("con el puerto ocupado, también", c == 1 and "el puerto 81 ya lo usa otro programa" in x and espera("", vive, 20), x)
    print("        dice:", x.replace("\n", "\n        "))

    # Lo que nombra la orden se copia a la carpeta del sistema. Si con lo nuevo no arranca, el que había sigue con lo suyo.
    ajustes = pathlib.Path("/etc/red/servidor")
    copias = lambda: {p.name: p.stat().st_mtime_ns for p in ajustes.iterdir() if p.name[0] != "."}
    habia = copias()
    (ANA / "mala").mkdir(exist_ok=True), (ANA / "mala/red.json").write_text('{"v": 1, "no": "sirve"}')
    c, x = red(*["mala/red.json" if y == "red.json" else y for y in pon])
    paso("con un red.json que no sirve, llamado igual, vuelve el que había con el suyo, y no queda nada a medias", c == 1 and "He vuelto a dejar el que había" in x and espera("", vive, 30) and copias() == habia, x + str(list(ajustes.iterdir())))
    q = subprocess.Popen([ANA / "red-0.1.0/red", *pon, "--pais", "FR"], cwd=ANA, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=os.environ | {"SUDO_USER": "ana"})
    while (l := q.stdout.readline()) and "Lo enciendo" not in l:
        pass
    time.sleep(1), q.send_signal(signal.SIGINT)
    x = q.stdout.read()
    paso("si se corta con Ctrl+C mientras arranca, vuelve el que había", q.wait(60) and "lo has cortado" in x and "He vuelto a dejar el que había" in x and espera("", vive, 30) and '"FR"' not in sale("systemctl", "cat", "red-servidor")[1] and copias() == habia, x)
    with open(ANA / "mala/modelo.gguf", "wb") as f:
        f.truncate(1 << 42)  # dice que ocupa 4 TB, y no ocupa nada
    (ANA / "mala/a-primero").symlink_to("/proc/self/mem")  # falla al leerlo: si un día no se mira antes, que no se llene el disco
    c, x = red(*["mala" if y == "ficheros" else y for y in pon])
    paso("si no cabe, lo dice antes de copiar nada, y el que había ni se entera", c == 1 and "No he copiado nada" in x and vive() and copias() == habia, x)
    print("        dice:", x.strip())
    (ANA / "a/mas").mkdir(parents=True), (ANA / "b/mas").mkdir(parents=True), (ANA / "a/mas/uno").write_text("uno"), (ANA / "b/mas/dos").write_text("dos")
    c, x = red(*["ficheros,a/mas,b/mas" if y == "ficheros" else y for y in pon])
    hay = sorted(str(p.relative_to(ajustes)) for p in ajustes.rglob("*") if p.name in ("uno", "dos"))
    paso("dos carpetas que se llaman igual no se pisan, y dice cuánto copia", c == 0 and re.search(r"Copio [0-9,]+ [KMG]B a /etc/red/servidor", x) and len(hay) == 2 and vive(), x + str(hay))

    # Esa carpeta la puede tocar más gente. Un enlace puesto por ella no sirve para llevarse un fichero del administrador.
    ana, modelo = pwd.getpwnam("ana"), ANA / "ficheros/modelo.gguf"
    def enlaza(a):
        modelo.unlink(missing_ok=True), modelo.symlink_to(a), os.lchown(modelo, ana.pw_uid, ana.pw_gid)
    for n, modo in (("secreto.txt", 0o600), ("abierto.txt", 0o644)):  # el segundo deja leer a cualquiera, pero nadie más llega a /root
        f = pathlib.Path("/root") / n
        f.write_text("solo de root"), f.chmod(modo), enlaza(f)
        c, x = red(*pon)
        paso(f"un enlace de Ana a {f} no se copia, y dice cuál es y qué hacer", c == 1 and f"{modelo}: es un enlace a {f}" in x and "pon ahí una copia" in x and vive() and sale("grep", "-rl", "solo de root", "/etc/red")[0] == 1, x)
        f.unlink()
    print("        dice:", x.strip())
    (ANA / "blobs").mkdir(), (ANA / "blobs/suyo").write_text("de Ana"), (ANA / "blobs/suyo").chmod(0o600), os.chown(ANA / "blobs/suyo", ana.pw_uid, ana.pw_gid), enlaza("../blobs/suyo")
    (ajustes / "notas.txt").write_text("a mano")
    c, x = red(*pon)
    copia = next(ajustes.rglob("modelo.gguf"), ajustes)
    de_otros = [sale("setpriv", f"--reuid={u}", f"--regid={u}", "--clear-groups", "cat", copia)[0] for u in (ana.pw_uid, 65534)]
    paso("uno a un fichero suyo, como los de Hugging Face, sí; y la copia la lee el servicio y nadie más", c == 0 and vive() and copia.is_file() and not copia.is_symlink() and dentro(pid("servidor"), "cat", copia)[1] == "de Ana" and all(de_otros), x + str(de_otros))
    modelo.unlink()
    c, y = red(*pon)
    # El nombre de una carpeta lo elige quien la crea, y la orden se escribe en un fichero que systemd lee por líneas.
    mala, unidad = ANA / "mod\n[Service]\nEnvironment=COLADO=si\n#", pathlib.Path("/etc/systemd/system/red-servidor.service")
    mala.mkdir(), (mala / "uno").write_text("uno")
    antes = unidad.read_text()
    c, z = red(*[mala if o == "ficheros" else o for o in pon])
    paso("una carpeta con un salto de línea en el nombre no mete nada en el fichero de systemd, y lo dice", c != 0 and "salto de línea" in z and "Puesto." not in z and unidad.read_text() == antes and "COLADO" not in antes and vive(), z)
    for p in [p for p in ajustes.iterdir() if p.is_dir()]:
        shutil.rmtree(p)
    shutil.copytree(ANA / "ficheros", ANA / "otros")
    c, z = red(*["otros" if o == "ficheros" else o for o in pon])
    paso("si alguien borra a mano lo que copió el programa, el servicio se puede volver a poner", c == 0 and vive(), z)
    c, y = red(*pon)
    paso("lo que alguien dejó a mano en la carpeta del sistema sigue ahí, y lo dice; también al repetir la orden", c == 0 and (ajustes / "notas.txt").read_text() == "a mano" and "«notas.txt»" in x and "«notas.txt»" in y and len(list(ajustes.iterdir())) == 4, x + y)

    c, x = red("servicio", "poner", "contesta", "--red", "red.json", "--responsable", "Ana", "--contacto", "ana@ejemplo.org", "--pais", "ES")
    paso("quien contesta preguntas, igual; sin cartera, dice cómo tener una que se pueda recuperar", c == 0 and "cartera crear --sin-contrasena --datos /var/lib/red" in x, x)
    c, x = red("servicio", "poner", "mesa", "--red", "red.json", "--url", "http://127.0.0.1:8080", "--prueba", "prueba.json", "--si")
    paso("una mesa crea su cartera, avisa de las 12 palabras y da la orden exacta para verlas", c == 0 and "12 PALABRAS" in x and "cartera exportar --datos /var/lib/red" in x, x + sale("journalctl", "-u", "red-mesa", "-n", "20", "--no-pager")[1])
    orden = re.search(r"sudo (\S+) (cartera exportar --datos \S+)", x)
    c, y = sale(*orden[0].split()[1:], "--si", cwd=ANA) if orden else (1, "no hay orden")
    paso("y esa orden las enseña", c == 0 and len(re.findall(r"^ ?\d+\. [a-z]+$", y, re.M)) == 12, "")
    c, x = red("servicio", "poner", "mesa", "--red", "red.json", "--url", "http://127.0.0.1:8080", "--prueba", "prueba.json", "--si")
    paso("la segunda vez ya no avisa", c == 0 and "12 PALABRAS" not in x, x)
    c, x = red("servicio", "ver")
    paso("los tres salen encendidos", c == 0 and x.count("en marcha desde el") == 3, x)
    print("        dice:", x.replace("\n", "\n        "))

    c, x = red("servicio", "poner", "silla", "presentarse", "--regla", "regla.json", "--url", f"http://{ENTRA}", "--escucha", ENTRA)
    paso("con un servidor ya puesto no hace falta otro servicio para la candidatura, y dice qué escribir", c == 1 and "silla presentarse" in x and "/var/lib/red" in x and vive(), x)
    c, x = red("servicio", "quitar", "servidor")
    paso("al quitarlo se va lo que copió el programa, y se queda lo que dejó alguien", c == 0 and [p.name for p in ajustes.iterdir()] == ["notas.txt"] and "«notas.txt»" in x, x)
    (ajustes / "notas.txt").unlink()
    c, x = red("servicio", "poner", "silla", "presentarse", "--regla", "regla.json", "--url", f"http://{ENTRA}", "--escucha", ENTRA)
    ve = lambda: json.loads(r.get(f"http://{ENTRA}/v1/nacer"))["candidatura"]
    paso("la candidatura se queda puesta y se ve", c == 0 and "Candidatura de la cuenta" in x and ve()["f"], x + sale("journalctl", "-u", "red-candidatura", "-n", "20", "--no-pager")[1])
    suya = ve()
    c, x = red(*pon)
    paso("al poner el servidor en el mismo sitio, la enseña él y el otro servicio se va", c == 0 and ve() == suya and not pathlib.Path("/etc/systemd/system/red-candidatura.service").exists(), x)

    # Conseguir un puesto, como lo dice docs/nacer-sin-dueno.md: la cartera con la que se ha enseñado llega al servidor con sus 12 palabras, y uno se presenta sin reiniciar nada.
    palabras = " ".join(re.findall(r"^ ?\d+\. ([a-z]+)$", red("cartera", "exportar", "--si", "--datos", DATOS)[1], re.M))
    cuenta = lambda: json.loads(red("cartera", "ver", "--json", "--datos", DATOS)[1])["cuenta"]
    antes = cuenta()
    (DATOS / "cartera.json").unlink(), (DATOS / "nacer.json").unlink()
    c, x = red("cartera", "crear", "--recuperar", "--sin-contrasena", "--datos", DATOS, input=palabras + "\n")
    paso("la misma cartera se lleva al servidor con sus 12 palabras", c == 0 and cuenta() == antes, x)
    c, x = red(*pon[:3], "--pedir-sillas", "--cartera", DATOS, *pon[3:])
    paso("y el servidor la abre", c == 0 and vive() and not sale("find", DATOS, "!", "-user", "red")[1], x + sale("journalctl", "-u", "red-servidor", "-n", "20", "--no-pager")[1])
    c, x = red("silla", "presentarse", "--regla", "regla.json", "--datos", DATOS, "--url", f"http://{ENTRA}")
    paso("uno se presenta con el servidor encendido, y ya se ve, sin reiniciarlo", c == 0 and "Tu servidor ya la enseña" in x and ve() != suya, x)

    # Con el paquete .deb el programa está en otro sitio, no hay que copiarlo, y la orden se llama «colmena».
    lib, orden = pathlib.Path("/usr/lib/colmena"), pathlib.Path("/usr/bin/colmena")
    lib.mkdir(exist_ok=True), shutil.copy(prog, lib / "red"), (lib / "paquete.txt").write_text("deb\n")
    orden.is_symlink() or orden.symlink_to("../lib/colmena/red")
    c, x = sale(orden, *pon, cwd=ANA, env=os.environ | {"SUDO_USER": "ana"})
    y, z = sale(orden, "servicio", "ver", cwd=ANA, env=os.environ | {"SUDO_USER": "ana"})[1], sale("systemctl", "cat", "red-servidor")[1]
    paso("instalado con el .deb, la orden que dice es «colmena», y el servicio usa el programa del paquete", c == 0 and vive() and "sudo colmena servicio quitar servidor" in x + y and "red servicio" not in x + y and 'ExecStart="/usr/lib/colmena/red"' in z, x + y + z)

    red("cartera", "crear", "--sin-contrasena", "--datos", "/home/ana/voluntario")
    visto, codigo, dicho = en_terminal(["/home/ana/red-0.1.0/red", "nodo", "--red", ANA / "red.json", "--datos", "/home/ana/voluntario", "--huecos", "1", "--estado", "2s"], rb"Entregado hoy, pendiente de comprobar: [1-9]")
    paso("quien cierra la ventana con «red nodo» en marcha no lo corta: entrega y sale bien", visto and codigo == 0, (visto, codigo, dicho[-700:]))


def despues():
    c, x = red("servicio", "ver")
    paso("después de reiniciar, los tres han vuelto solos", c == 0 and x.count("en marcha desde el") == 3 and espera("", vive, 60), x)
    paso("y siguen sin ser administradores", {pwd.getpwuid(os.stat(f"/proc/{pid(n)}").st_uid).pw_name for n in ("servidor", "mesa", "contesta")} == {"red"}, "")
    for n in ("contesta", "mesa", "servidor"):
        c, x = red("servicio", "quitar", n)
    paso("al quitarlos no queda ninguno, ni su programa", c == 0 and not vive() and not list(pathlib.Path("/etc/systemd/system").glob("red-*")) and not list(pathlib.Path("/opt/red/versiones").glob("*")), x)
    paso("los datos siguen, y dice dónde y qué apuntar antes de borrarlos", (DATOS / "cartera.json").exists() and (DATOS / "claves.json").exists() and "/var/lib/red" in x and "12 palabras" in x, x)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--red", required=True)
    ap.add_argument("--despues", action="store_true")
    a = ap.parse_args()
    if os.environ.get("DESECHABLE") != "si" or os.geteuid() or not os.path.isdir("/run/systemd/system"):
        sys.exit("solo en una máquina que se pueda tirar, con systemd y como administrador: DESECHABLE=si")
    print("SIMULACIÓN. De mentira: la cadena, el azar y la IA. De verdad: systemd, el usuario, los permisos y los puertos.", flush=True)
    despues() if a.despues else primera(pathlib.Path(a.red).resolve())
    mal = [x for x in r.resultados if not x["bien"]]
    print(f"\n{len(r.resultados) - len(mal)} de {len(r.resultados)} bien")
    return 1 if mal else 0


if __name__ == "__main__":
    sys.exit(main())
