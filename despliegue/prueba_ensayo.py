"""Pruebas de ensayo.py y nube.py sin servidores, sin cadena y sin salir a internet. Las lanza despliegue_test.go."""
import base64, contextlib, io, json, os, pathlib, re, tempfile, time, unittest
from unittest import mock

TMP = pathlib.Path(tempfile.mkdtemp())
os.environ |= {"RED_SECRETOS": str(TMP / "secretos"), "RED_ESTADO": str(TMP / "secretos/servidores.json"), "RED_CONF": str(TMP / "conf.json")}
AQUI = pathlib.Path(__file__).resolve().parent
C = json.loads((AQUI / "servidores.json").read_text())
C["llaves"] = {"publicas": {"K1": "1" * 64, "K2": "2" * 64, "K3": "3" * 64}, "solo_hasta": int(time.time()) + 86400}
C["programa"], C["ordenes"] = {"url": "https://ejemplo.invalid/red", "sha256": "a" * 64}, ["https://ejemplo.invalid/orden.json"]
CODIGO = "BBFK-HH91-MB78-3VTF-2XZW-VV22-3A2Z-ENJS-E3C8-5YYY-19V2-4XGZ-D051-CY89"  # el de unas palabras públicas (interno/copia)
C["codigo_copia"] = CODIGO.lower().replace("-", " ").replace("1", "l")  # copiado a mano
(TMP / "conf.json").write_text(json.dumps(C))
import ensayo, nube


def paquete(i, puestos, **cambios):
    """Lo que da un servidor: aquí no hace falta que se abra."""
    return {"v": 1, "servidor": i, "codigo": CODIGO, "puestos": puestos, "enc": "e", "ct": "c" + i, **cambios}


def equis(n): return base64.urlsafe_b64encode(bytes([n]) * 32).decode().rstrip("=")


class Red(unittest.TestCase):
    """Tres servidores de mentira que leen la última orden publicada, como hace el cuidador."""

    def setUp(self):
        self.addCleanup(mock.patch.stopall)
        ensayo.D.mkdir(parents=True, exist_ok=True)
        (ensayo.S / "servidores.json").write_text(json.dumps({i: {"id": i + "1"} for i in "abc"}))
        ensayo.guardar("altas.json", {i: {"id": i + "1", "url": f"https://{i}.prueba", "ip": f"192.0.2.{n}", "pais": "ES", "publicas": {
            "servicio": "0x" + str(n) * 40, "clave_x": equis(n), "puestos": {str(k): "0x" + str(k + 1) * 40 for k in C["servidores"][i]["puestos"]}}} for n, i in enumerate("abc", 1)})
        for f in [ensayo.D / x for x in ("orden.json", "vigente.json", "reiniciados.json")] + [*ensayo.D.glob("*llaves-*.json")]:
            f.unlink(missing_ok=True)
        self.dadas, self.van, self.rotos, self.cerrados, self.sin_numero = [], dict.fromkeys("abc", 0), set(), set(), False
        self.reloj = time.time()
        mock.patch.object(ensayo, "publicar", lambda f, m: self.dadas.append(self.llega(ensayo.leer("orden.json")))).start()
        mock.patch.object(ensayo, "firmar", self.firma).start()
        mock.patch.object(ensayo, "bajar", self.contesta).start()
        mock.patch.object(ensayo.time, "sleep", self.pasa).start()
        mock.patch.object(ensayo.time, "time", lambda: self.reloj).start()
        self.sale = io.StringIO()
        s = contextlib.redirect_stdout(self.sale)
        s.__enter__()
        self.addCleanup(s.__exit__, None, None, None)

    def pasa(self, s): self.reloj += s

    def firma(self, o, quienes):
        ensayo.guardar("orden.json", o)
        return b"firmada"

    def llega(self, o):
        for i in o["solo"] or "abc":
            if i not in self.rotos:
                self.van[i] = o["num"]
        self.ultima = o
        return o

    def contesta(self, u, plazo=30):
        nombre = u.split("/")[2]
        i = nombre[0] if nombre.endswith(".prueba") else "abc"[int(nombre[-1]) - 1]
        if u.split("?")[0].endswith("/orden.json"):
            return json.dumps({"num": self.van[i], "mala": self.ultima["num"] if i in self.rotos and i in (self.ultima["solo"] or "abc") else 0}).encode()
        if i in self.cerrados or not nombre.endswith(".prueba") and self.sin_numero:
            raise OSError("no contesta (simulado)")
        return b"ok" if u.endswith("/v1/salud") else json.dumps({"problemas": [], "version": "x"}).encode()

    def test_primero_a_uno_y_luego_a_todos(self):
        ensayo.orden(["a=parar:60"], [], "")
        self.assertEqual([o["solo"] for o in self.dadas], [["b"], []])  # «a» contesta a personas: nunca es el primero
        self.assertEqual([o["num"] for o in self.dadas], [1, 2])
        self.assertEqual([list(o["simulacro"]) for o in self.dadas], [[], ["a"]])  # la avería, una sola vez
        self.assertEqual(self.dadas[0] | {"num": 0, "solo": 0, "simulacro": 0, "caduca": 0}, self.dadas[1] | {"num": 0, "solo": 0, "simulacro": 0, "caduca": 0})

    def test_una_averia_mal_pedida_no_parece_superada(self):
        """El servidor no hace caso a lo que no entiende: sin este aviso se creería que la red ha aguantado la avería."""
        for x in ("b=apagar:300", "d=parar:300", "b=parar:3601", "b=parar:0", "b=parar", "b:parar=300"):
            with self.assertRaises(SystemExit) as e:
                ensayo.orden([x], [], "")
            self.assertIn(f"no entiendo la avería «{x}»", str(e.exception))
        self.assertEqual(self.dadas, [])

    def test_si_el_primero_falla_los_demas_no_se_tocan(self):
        for que, cambiar in {"no arranca": lambda: self.rotos.add("b"), "no se ve desde fuera": lambda: self.cerrados.add("b")}.items():
            with self.subTest(que):
                self.setUp()
                cambiar()
                with self.assertRaises(SystemExit) as x:
                    ensayo.orden([], [], "")
                self.assertIn("No se ha dado a los demás", str(x.exception))
                self.assertEqual([o["solo"] for o in self.dadas], [["b"]])
                self.assertEqual((self.van["a"], self.van["c"]), (0, 0))

    def test_no_se_abre_sin_responsable_ni_sin_reiniciar(self):
        corre = mock.patch.object(ensayo, "corre", side_effect=AssertionError("no debía gastar nada")).start()
        c = json.loads(json.dumps(C))
        mock.patch.object(ensayo, "conf", lambda: c).start()

        def negado(texto, perfil="ensayo-publico"):
            with self.assertRaises(SystemExit) as x:
                ensayo.contratos(perfil, True)
            self.assertIn(texto, str(x.exception))
        negado("responsable")
        c["responsable"], c["contacto"] = "[EMPRESA]", "hola@ejemplo.invalid"
        negado("responsable")
        c["responsable"] = "Empresa de Prueba SL"
        # La página va dentro del programa de los servidores: una candidata hecha antes de rellenar los textos enseñaría los huecos.
        prog = mock.patch.object(ensayo, "bajar", return_value=b"\0[ERROR]\0Titular: Empresa. [PRIVACY E-MAIL]\0[A-Z]").start()
        negado("les falta: [PRIVACY E-MAIL]")
        prog.return_value = b"\0[ERROR]\0Titular: Empresa de Prueba SL.\0[A-Z]"
        negado("faltan por reiniciar y mirar desde fuera: a, b, c")
        ensayo.guardar("reiniciados.json", {"a": "a1", "b": "b1", "c": "otra máquina"})
        negado("faltan por reiniciar y mirar desde fuera: c")
        negado("cuentas_admitidas", "ensayo-cerrado")
        ensayo.guardar("reiniciados.json", {i: i + "1" for i in "abc"})
        mock.patch.object(ensayo, "RAIZ", TMP).start()
        c |= {"manifiesto": "m.json", "campanas": {"ensayo-publico": "c.json"}, "bancos": {"ensayo-publico": "b.jsonl"}}
        negado("falta el fichero")
        for n, x in {"m.json": "m", "b.jsonl": "b", "c.json": json.dumps({"manifiesto": ensayo.sha(b"m"), "banco": ensayo.sha(b"otro")})}.items():
            (TMP / n).write_text(x)
        negado("no es de ese modelo o de ese banco")
        (TMP / "c.json").write_text(json.dumps({"manifiesto": ensayo.sha(b"m"), "banco": ensayo.sha(b"b")}))
        c["dominio"] = "ejemplo.invalid"
        with mock.patch.object(ensayo.socket, "gethostbyname", side_effect=OSError("no existe")):
            negado("a.ejemplo.invalid todavía no apunta a 192.0.2.1")
        c["dominio"] = ""
        negado("no hay copia de las llaves")
        p = {i: a["publicas"]["puestos"] for i, a in ensayo.altas().items()}
        ensayo.guardar("copia-llaves-1.json", {"codigo": CODIGO, "paquetes": [paquete("a", p["a"]), paquete("b", p["b"]), paquete("c", p["c"] | {"8": "0x" + "a" * 40})]})
        ensayo.guardar("copia-llaves-2.json", "{")
        negado("no hay copia de las llaves")  # la que hay es de una máquina que ya no es
        corre.assert_not_called()

    def test_con_la_copia_buena_se_crean_los_contratos(self):
        c = C | {"cuentas_admitidas": ["0x" + "1" * 40], "manifiesto": "m1.json", "campanas": {"ensayo-cerrado": "c1.json"}, "bancos": {"ensayo-cerrado": "b1.jsonl"}}
        for n, x in {"m1.json": "m", "b1.jsonl": "b", "c1.json": json.dumps({"manifiesto": ensayo.sha(b"m"), "banco": ensayo.sha(b"b")})}.items():
            (TMP / n).write_text(x)
        mock.patch.object(ensayo, "conf", lambda: c).start()
        mock.patch.object(ensayo, "RAIZ", TMP).start()
        corre = mock.patch.object(ensayo, "corre", return_value="").start()
        f = {"codigo": CODIGO, "paquetes": [paquete(i, a["publicas"]["puestos"]) for i, a in ensayo.altas().items()]}
        ensayo.guardar("copia-llaves-1.json", f)
        ensayo.contratos("ensayo-cerrado", True)
        orden = list(corre.call_args.args)
        self.assertEqual((orden[1], orden[orden.index("--copia") + 1]), ("desplegar", ensayo.D / "copia-llaves-1.json"))

    def test_la_copia_se_guarda_solo_si_cuadra(self):
        puestos = {i: a["publicas"]["puestos"] for i, a in ensayo.altas().items()}
        dan = {i: paquete(i, puestos[i]) for i in "abc"}
        ver = []

        def corre(*o, **k):
            if o[-2] == "copia":
                return json.dumps(dan[o[-1]])
            ver.append(o)
            return "vista"
        mock.patch.object(ensayo, "corre", corre).start()
        otra = nube.codigo_de(bytes([9]) * 32)
        for que, (i, p, dice) in {
            "para otro código": ("b", paquete("b", puestos["b"], codigo=otra), "otro código"),
            "un servidor da la de otro": ("b", dan["a"], "cada uno una vez"),
            "dos puestos con la misma llave": ("c", paquete("c", puestos["c"] | {"8": puestos["a"]["0"]}), "cada uno una vez"),
            "falta un puesto": ("c", paquete("c", {k: puestos["c"][k] for k in ("2", "5")}), "cada uno una vez"),
            "otra dirección": ("c", paquete("c", puestos["c"] | {"8": "0x" + "a" * 40}), "no es la de los puestos"),
            "lo cerrado repetido": ("c", paquete("c", puestos["c"], ct="ca"), "cada uno una vez"),
        }.items():
            with self.subTest(que), mock.patch.dict(dan, {i: p}), self.assertRaises(SystemExit) as x:
                ensayo.copia_llaves()
            self.assertIn(dice, str(x.exception))
            self.assertEqual(list(ensayo.D.glob("copia-llaves-*")), [])
        ensayo.copia_llaves()
        ensayo.copia_llaves()  # repetirlo no hace otra: la dueña ya ha probado esa
        f, = ensayo.D.glob("copia-llaves-*.json")
        j = json.loads(f.read_text())
        self.assertEqual((j["codigo"], [p["servidor"] for p in j["paquetes"]], f.stat().st_mode & 0o777), (CODIGO, ["a", "b", "c"], 0o600))
        self.assertIn("red silla copia probar", " ".join(j["lee_esto"]))
        self.assertEqual([o[1:] for o in ver], [("silla", "copia", "ver", f)] * 2)

    def test_las_llaves_recuperadas_salen_solo_cerradas_para_su_maquina(self):
        hay = ensayo.altas()
        para = ensayo.codigo_maquina(hay["b"])
        self.assertEqual(para, nube.codigo_de(bytes([2]) * 32))

        def negado(p, dice):
            ensayo.guardar("llaves-b.json", p)
            with self.assertRaises(SystemExit) as x:
                ensayo.orden([], [], "")
            self.assertIn(dice, str(x.exception))
            self.assertEqual(self.dadas, [])  # no se ha publicado nada
        bueno = paquete("", hay["b"]["publicas"]["puestos"], codigo=para)
        negado({"v": 1, "puestos": {"1": "11" * 32}, "servicio": "22" * 32}, "no son llaves cerradas")  # un claves.json puesto ahí por error
        negado(bueno | {"clave": "11" * 32}, "no son llaves cerradas")
        with mock.patch.object(json, "dumps", return_value='{"v": 1, "serv'):  # copiado a medias
            ensayo.guardar("llaves-b.json", None)
        with self.assertRaises(SystemExit) as x:
            ensayo.orden([], [], "")
        self.assertIn("no son llaves cerradas", str(x.exception))
        negado(bueno | {"codigo": CODIGO}, "para la máquina b de ahora")
        negado(bueno | {"puestos": {"1": "0x" + "a" * 40}}, "nació con otras llaves")
        ensayo.guardar("llaves-b.json", bueno)
        mock.patch.object(ensayo, "crudo", lambda r: r).start()
        ensayo.orden([], [], "")
        x = self.ultima["extras"]["llaves-b.json"]
        self.assertEqual(x["sha256"], ensayo.sha((ensayo.D / "llaves-b.json").read_bytes()))

    def test_un_repositorio_privado_se_descubre_antes_de_crear_maquinas(self):
        mock.patch.object(ensayo, "repo", lambda: "cuenta/repositorio").start()
        mock.patch.object(ensayo, "bajar", side_effect=OSError("HTTP Error 404: Not Found")).start()
        with self.assertRaises(SystemExit) as x:
            ensayo.version("v0.1.0-rc1")
        self.assertIn("¿Es público el repositorio?", str(x.exception))

    def test_una_clave_sin_su_parte_publica_no_se_pisa(self):
        c = {"llaves": {"publicas": {}, "solo_hasta": 0}}
        mock.patch.object(ensayo, "conf", lambda: c).start()
        k = ensayo.fichero_clave("K1")
        k.write_text("privada")
        self.addCleanup(k.unlink)
        with self.assertRaises(SystemExit) as x:
            ensayo.claves()
        self.assertIn("no su parte pública", str(x.exception))
        self.assertEqual(k.read_text(), "privada")

    def test_mirar_avisa(self):
        ensayo.orden([], [], "")
        ensayo.mirar()
        self.assertIn("todo bien", self.sale.getvalue())
        self.van["c"] = 1
        self.reloj += 75 * 86400
        with self.assertRaises(SystemExit) as x:
            ensayo.mirar()
        self.assertIn("c: va por la orden 1 y la última es la 2", str(x.exception))
        self.assertIn("caduca pronto", str(x.exception))

    def test_la_direccion_de_repuesto_avisa_pero_no_frena(self):
        ensayo.guardar("vigente.json", {"perfil": "ensayo-publico"})
        ensayo.guardar("red-ensayo-publico.json", {"contratos": {"liquidador": "0xaa"}})
        mock.patch.object(ensayo, "base_orden", lambda: ({"v": 1}, {})).start()
        mock.patch.object(ensayo.subprocess, "run", return_value=mock.Mock(stdout="", stderr="a 1 de 3 no les llega", returncode=1)).start()
        otra, self.sin_numero = ensayo.bajar, True
        mock.patch.object(ensayo, "bajar", lambda u, p=30: b'{"red":{"contratos":{"liquidador":"0xAA"}}}' if u.endswith("/v1/red") else otra(u, p)).start()
        ensayo.orden([], [], "")
        self.assertEqual(len(self.dadas), 2)
        with self.assertRaises(SystemExit) as x:
            ensayo.mirar()
        self.assertIn("a: sin repuesto si fallan los nombres", str(x.exception))
        self.assertIn("no les llega. Para rellenarlas: ensayo.py comisiones ensayo-publico", str(x.exception))


    def test_se_reconocen_todos_los_huecos_de_los_textos_legales(self):
        legal = (AQUI.parent / "web/src/textos/legal.ts").read_bytes()
        mock.patch.object(ensayo, "bajar", return_value=legal).start()
        self.assertEqual(ensayo.textos_sin_rellenar(), sorted(set(re.findall(r"\[[A-ZÁÉÍÓÚÑ][^]\n]*]", legal.decode()))))

    def test_sin_cadena_no_se_pide_dinero(self):
        ensayo.guardar("vigente.json", {"perfil": "ensayo-publico"})
        mock.patch.object(ensayo, "fallos_fuera", lambda i, p: []).start()
        mock.patch.object(ensayo.subprocess, "run", return_value=mock.Mock(stdout="", stderr="ningún punto de acceso a la cadena responde", returncode=1)).start()
        with self.assertRaises(SystemExit) as x:
            ensayo.mirar()
        self.assertIn("ningún punto de acceso", str(x.exception))
        self.assertNotIn("Para rellenarlas", str(x.exception))


class Empresa:
    """Una empresa de mentira, tan quisquillosa como las de verdad: lo borrado ya no existe y apagar tarda un rato."""

    def __init__(self): self.vivas, self.n = {}, 0

    def crear(self, c, texto, et):
        self.n += 1
        self.vivas[self.n] = ["running"]
        return self.n

    def ver(self, i):
        if i not in self.vivas:
            raise SystemExit("404")
        l = self.vivas[i]
        return f"192.0.2.{i}", l.pop(0) if len(l) > 1 else l[0]

    def apagar(self, i):
        assert self.vivas[i] == ["running"], "ya estaba apagada"
        self.vivas[i] = ["shutting_down", "shutting_down", "offline"]

    def encender(self, i):
        assert self.vivas[i] == ["offline"], "todavía se está apagando"
        self.vivas[i] = ["booting", "running"]

    def borrar(self, i): del self.vivas[i]


class Rehacer(unittest.TestCase):
    """Si una máquina sale mal se borra y se crea otra: nada de la anterior puede quedar."""

    def setUp(self):
        self.addCleanup(mock.patch.stopall)
        for f in (ensayo.D / "altas.json", ensayo.S / "servidores.json"):
            f.unlink(missing_ok=True)
        self.reloj, emp = time.time(), Empresa()
        mock.patch.object(ensayo.time, "time", lambda: self.reloj).start()  # es el mismo reloj en los dos guiones
        mock.patch.object(ensayo.time, "sleep", lambda s: setattr(self, "reloj", self.reloj + s)).start()
        mock.patch.dict(nube.EMPRESAS, dict.fromkeys(nube.EMPRESAS, emp)).start()
        mock.patch.object(nube, "contesta", lambda u: True).start()
        self.sin = set()
        mock.patch.object(nube, "alta", self.alta).start()
        mock.patch.object(ensayo, "corre", self.nube).start()
        mock.patch.object(ensayo.subprocess, "run", lambda o, **k: mock.Mock(returncode=0, stdout=self.nube(*o))).start()
        s = contextlib.redirect_stdout(io.StringIO())
        s.__enter__()
        self.addCleanup(s.__exit__, None, None, None)

    def alta(self, i):
        n = nube.leer()[i]["id"]
        return "x.prueba", {"servicio": f"cartera {n}", "clave_x": equis(n), "puestos": {} if n in self.sin else {"0": f"llave {n}"}}

    def nube(self, *o):
        with mock.patch.object(nube.sys, "argv", [str(x) for x in o[1:]]), contextlib.redirect_stdout(io.StringIO()) as s:
            nube.main()
        return s.getvalue()

    def test_una_maquina_rehecha_no_hereda_las_claves_de_la_anterior(self):
        ensayo.encender()
        self.assertEqual(ensayo.altas()["b"]["publicas"]["servicio"], "cartera 2")
        self.nube("python3", "nube.py", "borrar", "b")
        self.assertEqual(sorted(ensayo.altas()), ["a", "c"])  # con las claves de una máquina borrada no se crea ni se paga nada
        for f in (lambda: ensayo.contratos("ensayo-cerrado", True), lambda: ensayo.comisiones("ensayo-cerrado", 10, True), lambda: ensayo.orden([], [], "")):
            with self.assertRaises(SystemExit) as x:
                f()
            self.assertIn("todos los servidores: ensayo.py encender", str(x.exception))
        ensayo.encender()
        self.assertEqual({i: a["publicas"]["servicio"] for i, a in ensayo.altas().items()}, {"a": "cartera 1", "b": "cartera 4", "c": "cartera 3"})

    def test_para_recuperar_nace_sin_llaves(self):
        ensayo.encender()
        self.nube("python3", "nube.py", "borrar", "b")
        textos = mock.patch.object(nube, "texto", side_effect=nube.texto).start()
        self.sin = {4}
        with contextlib.redirect_stdout(io.StringIO()) as s:
            ensayo.encender(True)
        self.assertEqual([x.args[2] for x in textos.call_args_list], [True])
        self.assertIn("Código para mandarle las recuperadas (PASOS.md, «Si se pierde un servidor»): " + nube.codigo_de(bytes([4]) * 32), s.getvalue())
        self.assertEqual(ensayo.altas()["b"]["publicas"]["puestos"], {})
        # En cuanto llegan las recuperadas, la red se puede escribir ya con ellas: componer.py mirará que son las del contrato.
        p = paquete("", {"1": "0x" + "2" * 40}, codigo=nube.codigo_de(bytes([4]) * 32))
        self.addCleanup((ensayo.D / "llaves-b.json").unlink)
        ensayo.guardar("llaves-b.json", p)
        self.assertEqual(ensayo.altas()["b"]["publicas"]["puestos"], p["puestos"])
        ensayo.guardar("llaves-b.json", p | {"codigo": CODIGO})
        with self.assertRaises(SystemExit) as x:
            ensayo.altas()
        self.assertIn("para la máquina b de ahora", str(x.exception))

    def test_reiniciar_espera_a_que_este_apagada_y_se_puede_repetir(self):
        ensayo.encender()
        self.nube("python3", "nube.py", "reiniciar", "b")
        self.assertEqual(self.nube("python3", "nube.py", "estado", "b").split()[-1], "booting")
        nube.EMPRESAS["linode"].vivas[2] = ["offline"]  # la vez anterior se quedó a medias
        self.nube("python3", "nube.py", "reiniciar", "b")


class Copia(unittest.TestCase):
    def test_sin_codigo_de_copia_no_se_crea_ninguna_maquina(self):
        self.addCleanup(mock.patch.stopall)
        (ensayo.S / "servidores.json").unlink(missing_ok=True)
        emp = mock.Mock()
        mock.patch.dict(nube.EMPRESAS, dict.fromkeys(nube.EMPRESAS, emp)).start()
        mock.patch.object(nube.sys, "argv", ["nube.py", "crear", "b"]).start()
        for x in ("", CODIGO[:-5], CODIGO[:-1] + "8", CODIGO[5:10] + CODIGO[:5] + CODIGO[10:], CODIGO.replace("B", "U"), "[CÓDIGO]"):
            with self.subTest(x), mock.patch.dict(nube.CONF, {"codigo_copia": x}), self.assertRaises(SystemExit) as e:
                nube.main()
            self.assertIn("«codigo_copia» falta", str(e.exception))
        emp.crear.assert_not_called()
        t = nube.texto("b", "secreto")
        self.assertIn(f"COPIA='{CODIGO}'", t)
        self.assertIn("PUESTOS='1,4,7'", t)
        self.assertIn("PUESTOS=''", nube.texto("b", "secreto", True))

    def test_la_copia_viene_sellada(self):
        self.addCleanup(mock.patch.stopall)
        ensayo.S.mkdir(parents=True, exist_ok=True)
        (ensayo.S / "servidores.json").write_text(json.dumps({"b": {"codigo": "secreto", "ip": "192.0.2.2"}}))
        pide, b = [], b'{"v": 1}'

        def abrir(u, timeout):
            pide.append(u)
            if "sslip" in u:
                raise OSError("ese servicio de nombres no va")
            r = mock.MagicMock()
            r.__enter__.return_value = mock.Mock(read=lambda: b, headers={"X-Sello": nube.sello("secreto", b'da la copia|{"v": 1}')})
            return r
        mock.patch.object(nube.urllib.request, "urlopen", abrir).start()
        self.assertEqual(nube.copia("b"), {"v": 1})
        ms, s = re.fullmatch(r"https://192-0-2-2\.nip\.io/copia-llaves\.json\?ms=(\d+)&sello=(.+)", pide[1]).groups()
        self.assertEqual(s, nube.sello("secreto", f"pide la copia|{ms}".encode()))
        self.assertNotIn("secreto", " ".join(pide))
        b = b'{"v": 2}'  # cambiada por el camino
        with self.assertRaises(SystemExit) as x:
            nube.copia("b")
        self.assertIn("no cuadra", str(x.exception))


class Nube(unittest.TestCase):
    def test_reiniciar_apaga_de_verdad_y_mira_desde_fuera(self):
        pasos, estado = [], ["active"]

        class Falsa:
            def apagar(s, i): pasos.append("apagar"); estado[0] = "off"
            def encender(s, i): pasos.append("encender"); estado[0] = "active"
            def ver(s, i): return "192.0.2.1", estado[0]
        self.addCleanup(mock.patch.stopall)
        reloj = [0]
        mock.patch.object(nube.time, "time", lambda: reloj[0]).start()
        mock.patch.object(nube.time, "sleep", lambda s: reloj.__setitem__(0, reloj[0] + s)).start()
        mock.patch.dict(nube.EMPRESAS, {"digitalocean": Falsa()}).start()
        visto = mock.patch.object(nube, "contesta", side_effect=lambda u: pasos.append(u) or u.endswith("nip.io")).start()
        nube.reiniciar("c", {"empresa": "digitalocean", "id": 1, "ip": "192.0.2.1"})
        self.assertEqual(pasos, ["apagar", "encender", "https://192-0-2-1.sslip.io", "https://192-0-2-1.nip.io"])
        visto.side_effect = lambda u: False  # el cortafuegos de fábrica lo ha dejado cerrado
        with self.assertRaises(SystemExit) as x:
            nube.reiniciar("c", {"empresa": "digitalocean", "id": 1, "ip": "192.0.2.1"})
        self.assertIn("no contesta desde fuera", str(x.exception))


if __name__ == "__main__":
    unittest.main()
