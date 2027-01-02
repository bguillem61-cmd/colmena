"""Pruebas de ensayo.py y nube.py sin servidores, sin cadena y sin salir a internet. Las lanza despliegue_test.go."""
import base64, contextlib, gzip, io, json, os, pathlib, re, sys, tempfile, time, unittest
from unittest import mock

TMP = pathlib.Path(tempfile.mkdtemp())
os.environ |= {"RED_SECRETOS": str(TMP / "secretos"), "RED_ESTADO": str(TMP / "secretos/servidores.json"), "RED_CONF": str(TMP / "conf.json")}
AQUI = pathlib.Path(__file__).resolve().parent
RAIZ = AQUI.parent
C = json.loads((AQUI / "servidores.json").read_text())
C["llaves"] = {"publicas": {"K1": "1" * 64, "K2": "2" * 64, "K3": "3" * 64}, "solo_hasta": int(time.time()) + 86400}
C["programa"], C["ordenes"] = {"url": "https://ejemplo.invalid/red", "sha256": "a" * 64}, ["https://ejemplo.invalid/orden.json"]
CODIGO = "BBFK-HH91-MB78-3VTF-2XZW-VV22-3A2Z-ENJS-E3C8-5YYY-19V2-4XGZ-D051-CY89"  # el de unas palabras públicas (interno/copia)
C["codigo_copia"] = CODIGO.lower().replace("-", " ").replace("1", "l")  # copiado a mano
(TMP / "conf.json").write_text(json.dumps(C))
import ensayo, nube


def privadas(*n):
    """Las partes privadas de las claves de las órdenes que hay en este ordenador."""
    ensayo.S.mkdir(parents=True, exist_ok=True)
    for x in ensayo.CLAVES:
        ensayo.fichero_clave(x).unlink(missing_ok=True)
    for x in n:
        ensayo.fichero_clave(x).write_text("de mentira")


privadas(*ensayo.CLAVES)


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
        for f in [ensayo.D / x for x in ("orden.json", "vigente.json", "reiniciados.json", "decisiones.json")] + [*ensayo.D.glob("*llaves-*.json")]:
            f.unlink(missing_ok=True)
        self.dadas, self.van, self.rotos, self.cerrados, self.sin_numero = [], dict.fromkeys("abc", 0), set(), set(), False
        self.reloj = time.time()
        mock.patch.object(ensayo, "clave_de_mirar", lambda: ("0x" + "9" * 40, TMP / "mirar.hex")).start()
        self.de_verdad = mock.patch.object(ensayo, "lo_que_queda", lambda i, p: [])
        self.de_verdad.start()
        mock.patch.object(ensayo, "publicar", lambda f, m: self.dadas.append(self.llega(ensayo.leer("orden.json")))).start()
        mock.patch.object(ensayo, "firmar", self.firma).start()
        mock.patch.object(ensayo, "bajar", self.contesta).start()
        self.sin_fichero = set()
        mock.patch.object(ensayo, "tiene", lambda u, s: (u, s) not in self.sin_fichero).start()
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

    def test_de_uno_en_uno(self):
        """Con dos servidores parados a la vez no quedan los seis puestos que hacen falta para firmar."""
        ensayo.orden(["a=parar:60"], [], "")
        self.assertEqual([o["solo"] for o in self.dadas], [["b"], ["b", "c"], []])  # «a» contesta a personas: siempre el último
        self.assertEqual([o["num"] for o in self.dadas], [1, 2, 3])
        self.assertEqual([list(o["simulacro"]) for o in self.dadas], [[], [], ["a"]])  # la avería, una sola vez
        igual = [o | {"num": 0, "solo": 0, "simulacro": 0, "caduca": 0} for o in self.dadas]
        self.assertEqual(igual, [igual[0]] * 3)
        self.dadas.clear()
        ensayo.orden([], [], "c")
        self.assertEqual([o["solo"] for o in self.dadas], [["c"], ["c", "b"], []])
        with self.assertRaises(SystemExit) as x:
            ensayo.orden([], [], "z")
        self.assertIn("no hay ningún servidor «z»", str(x.exception))

    def test_si_falla_uno_los_que_quedan_no_se_tocan(self):
        self.rotos.add("c")
        with self.assertRaises(SystemExit) as x:
            ensayo.orden([], [], "")
        self.assertIn("la orden 2 no ha ido bien en c: la versión nueva no arranca ahí", str(x.exception))
        self.assertIn("Ya la llevan bien: b.\nNo se ha dado a los demás", str(x.exception))
        self.assertEqual((self.van["a"], self.van["b"]), (0, 2))
        self.dadas.clear()
        self.rotos = {"a"}
        with self.assertRaises(SystemExit) as x:
            ensayo.orden([], [], "")
        self.assertIn("Ya la llevan bien: b, c.", str(x.exception))
        self.assertNotIn("los demás", str(x.exception))

    def test_todos_piden_los_puestos_que_queden_libres(self):
        ensayo.guardar("vigente.json", {"perfil": "ensayo-publico"})
        ensayo.guardar("red-ensayo-publico.json", {})
        for n in ("m.json", "c.json", "b.jsonl"):
            (TMP / n).write_text(n)
        mock.patch.object(ensayo, "RAIZ", TMP).start()
        mock.patch.object(ensayo, "crudo", lambda r: r).start()
        mock.patch.object(ensayo, "conf", lambda: C | {"manifiesto": "m.json", "campanas": {"ensayo-publico": "c.json"}, "bancos": {"ensayo-publico": "b.jsonl"}}).start()
        args = ensayo.base_orden()[0]["args"]
        self.assertEqual({i: a.count("--pedir-sillas") for i, a in args.items()}, {"a": 1, "b": 1, "c": 1})
        self.assertFalse(any("--cerrar-vacias" in a for a in args.values()))  # apagada mientras no lo decida una persona
        con = {**ensayo.conf(), "cerrar_vacias": True}
        mock.patch.object(ensayo, "conf", lambda: con).start()
        args = ensayo.base_orden()[0]["args"]
        self.assertEqual({i: a.count("--cerrar-vacias") for i, a in args.items()}, {"a": 1, "b": 1, "c": 1})
        # Con una opción que el programa no conozca, ningún servidor arrancaría con la orden.
        programa = (AQUI.parent / "cmd/red/servidor.go").read_text()
        for x in {x for a in args.values() for x in a if x[:2] == "--"}:
            self.assertIn(f'"{x[2:]}"', programa)

    def test_se_mira_que_cada_puerta_de_lo_que_hace_falta(self):
        """Sin el vocabulario nadie puede comprobar lo que se enseña al modelo, y no se notaría hasta el primer pago."""
        red = {"manifiesto": "a" * 64, "campana": "b" * 64, "contratos": {"liquidador": "0xabc"}, "perfil": {"ensenar": {"vocabulario": "e" * 64}}}
        ensayo.guardar("red-ensayo-cerrado.json", red)
        self.addCleanup((ensayo.D / "red-ensayo-cerrado.json").unlink)
        mock.patch.object(ensayo, "no_contesta", lambda u: "").start()
        mock.patch.object(ensayo, "suyos", lambda i, p: []).start()
        mock.patch.object(ensayo, "bajar", lambda u, plazo=30: json.dumps({"red": red}).encode()).start()
        self.assertEqual(ensayo.fallos_fuera("a", "ensayo-cerrado"), [])
        self.sin_fichero.add((ensayo.direcciones("a")[0], "e" * 64))
        self.assertEqual(ensayo.fallos_fuera("a", "ensayo-cerrado"), ["a no tiene el vocabulario del modelo"])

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
        c["servidores"]["c"]["puestos"] = [2, 5]
        negado("cada uno de los nueve puestos", "ensayo-cerrado")
        c["servidores"]["c"]["puestos"] = [2, 5, 8]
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
        # Repetirlo cuando ya existen solo escribe la red. Si ningún puesto es de estos servidores, no se da por buena.
        ensayo.guardar("contratos-ensayo-cerrado.json", {})
        self.addCleanup((ensayo.D / "contratos-ensayo-cerrado.json").unlink)
        suyos = mock.patch.object(ensayo, "suyos", return_value=[]).start()
        with self.assertRaises(SystemExit) as x:
            ensayo.contratos("ensayo-cerrado", True)
        self.assertIn("ninguno de los nueve puestos", str(x.exception))
        self.assertIsNone(ensayo.leer("vigente.json", None))
        suyos.return_value = [0]
        ensayo.contratos("ensayo-cerrado", True)
        self.assertEqual(ensayo.leer("vigente.json", {}), {"perfil": "ensayo-cerrado"})
        self.assertTrue(all("componer.py" in str(o.args[2]) for o in corre.call_args_list[-2:]), corre.call_args_list)

    def test_la_definitiva_solo_se_crea_con_todo_hecho(self):
        c = C | {"responsable": "Empresa de Prueba SL", "contacto": "hola@ejemplo.invalid", "moneda": {"nombre": "", "simbolo": ""}, "cuenta_empresa": "0x" + "2" * 40,
                 "manifiesto": "m2.json", "campanas": {"definitivo": "c2.json"}, "bancos": {"definitivo": "b2.jsonl"}}
        for n, x in {"m2.json": "m", "b2.jsonl": "b", "c2.json": json.dumps({"manifiesto": ensayo.sha(b"m"), "banco": ensayo.sha(b"b")}),
                     "contratos/abi/Moneda.bin": "60", "contratos/abi/Caja.bin": "61"}.items():
            (TMP / n).parent.mkdir(parents=True, exist_ok=True)
            (TMP / n).write_text(x)
        piezas = TMP / "contratos/node_modules/@openzeppelin"
        self.addCleanup(lambda: piezas.exists() and piezas.rmdir())
        for n, v in {"conf": lambda: c, "RAIZ": TMP, "textos_sin_rellenar": list}.items():
            mock.patch.object(ensayo, n, v).start()
        ensayo.guardar("reiniciados.json", {i: i + "1" for i in "abc"})
        ensayo.guardar("copia-llaves-1.json", {"codigo": CODIGO, "paquetes": [paquete(i, a["publicas"]["puestos"]) for i, a in ensayo.altas().items()]})
        gastos = []

        def corre(*o, **k):
            if "desplegar" in o:
                gastos.append(list(o))
            return "Copia del 1-1-2027. Huella: 0a1b2c3d4e5f6071\n"
        mock.patch.object(ensayo, "corre", corre).start()
        prueba, buena = TMP / "pruebas/resultados/ensayo-real.json", {"simulacion": False, "bien": True, "contratos": {"Caja": ensayo.sha(b"61"), "Moneda": ensayo.sha(b"60")}}
        prueba.parent.mkdir(parents=True, exist_ok=True)

        def negado(suya, *dice):
            with mock.patch("builtins.print") as p, self.assertRaises(SystemExit) as x:
                ensayo.contratos("definitivo", True, suya, "la frase")
            self.assertIn("no se ha creado nada", str(x.exception))
            falta = p.call_args_list[-1].args[0].splitlines()[1:]
            self.assertEqual(len(falta), len(dice), falta)
            for a, b in zip(falta, dice):
                self.assertIn(b, a)
        negado("", "nombre", "haya probado la copia", "la prueba cerrada", "npm ci")
        piezas.mkdir(parents=True)
        c["moneda"] = {"nombre": "Prueba", "simbolo": "PRB"}
        prueba.write_text(json.dumps(buena | {"simulacion": True}))
        negado("0a1b2c3d4e5f6072", "haya probado la copia", "la prueba cerrada")
        prueba.write_text(json.dumps(buena | {"contratos": {"Caja": ensayo.sha(b"61"), "Moneda": ensayo.sha(b"62")}}))
        negado("0a1b2c3d4e5f6071", "con otros contratos")
        self.assertEqual(gastos, [])
        prueba.write_text(json.dumps(buena))
        ensayo.contratos("definitivo", True, "0a1b2c3d4e5f6071", "la frase")
        o = gastos[0]
        self.assertEqual([o[o.index(x) + 1] for x in ("--nombre", "--simbolo", "--confirmo-definitivo", "--empresa")], ["Prueba", "PRB", "la frase", "0x" + "2" * 40])
        # El programa mira antes de crear nada que los puestos se abran con esos ficheros.
        self.assertEqual(o[o.index("--trabajo") + 1], ",".join(str(TMP / x) for x in ("m2.json", "c2.json", "b2.jsonl")))
        self.assertIn("--si", o)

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
            "un servidor da la de otro": ("b", dan["a"], "cada llave una vez"),
            "dos puestos con la misma llave": ("c", paquete("c", puestos["c"] | {"8": puestos["a"]["0"]}), "cada llave una vez"),
            "falta un puesto": ("c", paquete("c", {k: puestos["c"][k] for k in ("2", "5")}), "cada llave una vez"),
            "otra dirección": ("c", paquete("c", puestos["c"] | {"8": "0x" + "a" * 40}), "no es la de los puestos"),
            "lo cerrado repetido": ("c", paquete("c", puestos["c"], ct="ca"), "cada llave una vez"),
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

    def test_lo_que_se_permite_decidir_va_en_todas_las_ordenes(self):
        with self.assertRaises(SystemExit) as x:
            ensayo.orden([], [], "", ["x.json"])
        self.assertIn("todavía no hay red", str(x.exception))
        c = C | {"manifiesto": "m3.json", "campanas": {"local": "c3.json"}, "bancos": {"local": "b3.jsonl"}}
        for n in ("m3.json", "c3.json", "b3.jsonl"):
            (TMP / n).write_text(n)
        ensayo.guardar("vigente.json", {"perfil": "local"})
        ensayo.guardar("red-local.json", {"perfil": {"dia": 3}, "contratos": {"liquidador": "0xaa"}})
        publicado, llega, otra = {}, ensayo.publicar, ensayo.bajar
        for n, v in {"conf": lambda: c, "RAIZ": TMP, "crudo": lambda r: "https://ejemplo.invalid/" + r, "suyos": lambda i, p: [], "publicar": lambda f, m: publicado.update(f) or llega(f, m),
                     "bajar": lambda u, p=30: b'{"red":{"contratos":{"liquidador":"0xAA"}}}' if u.endswith("/v1/red") else otra(u, p)}.items():
            mock.patch.object(ensayo, n, v).start()
        corre = mock.patch.object(ensayo, "corre", return_value="lo que hará si se hace").start()
        caduca = lambda dias: time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(self.reloj + 3 * dias))
        vig = {"v": 1, "red": "0xaa", "vigencia": {"numero": 1, "sha256": "ab", "direccion": "https://ejemplo.invalid/vigencias/1/vigencia-1.json"}, "caduca": caduca(14)}
        pago = {"v": 1, "red": "0xaa", "pago": {"a": "0x1", "monedas": "5"}, "caduca": caduca(3)}
        (TMP / "vigencia-1/publicar").mkdir(parents=True)
        for n, b in {"accion.json": json.dumps(vig), "publicar/vigencia-1.json": "la vigencia", "publicar/cd": "la campaña"}.items():
            (TMP / "vigencia-1" / n).write_text(b)
        (TMP / "pago.json").write_text(json.dumps(pago))
        ensayo.orden([], [], "", [str(TMP / "vigencia-1/accion.json")])
        self.assertIn("lo que hará si se hace", self.sale.getvalue())  # quien da la orden ve lo que permite
        self.assertEqual(corre.call_args.args[1:4], ("silla", "accion", "ver"))
        self.assertEqual([o["decisiones"] for o in self.dadas], [{"permitidas": [vig], "vetar": []}] * 3)
        self.assertEqual({n: b for n, b in publicado.items() if n.startswith("vigencias/")}, {"vigencias/1/vigencia-1.json": b"la vigencia", "vigencias/1/cd": "la campaña".encode()})
        for a in self.ultima["args"].values():
            self.assertIn("--vetar-lo-que-no-conozca", a)
        for _ in range(2):  # repetirlo no la apunta dos veces
            ensayo.orden([], [], "", [str(TMP / "pago.json")], ["0x12"])
        ensayo.orden([], [], "")  # sin decir nada sigue valiendo lo dicho: si faltara, los puestos la vetarían
        self.assertEqual(self.ultima["decisiones"], {"permitidas": [vig, pago], "vetar": ["0x12"]})
        self.reloj += 3 * 44  # la del pago caducó hace 41 días de la red: ni aunque se anunciara el último se puede hacer ya
        ensayo.orden([], [], "")
        self.assertEqual(self.ultima["decisiones"], {"permitidas": [vig], "vetar": ["0x12"]})
        # Permitir una mejora que no cumple lo que se les pide hay que decirlo aparte, y deja de valer con ella.
        ensayo.orden([], [], "", [str(TMP / "vigencia-1/accion.json")], sin_cumplir=True)
        self.assertEqual(self.ultima["decisiones"], {"permitidas": [vig], "vetar": ["0x12"], "aunque_no_cumpla": ["ab"]})
        # Lo que se permitió en una red anterior no pasa a la siguiente: allí haría que los puestos no supieran qué vetar.
        ensayo.guardar("red-local.json", {"perfil": {"dia": 3}, "contratos": {"liquidador": "0xBB"}})
        self.assertEqual(ensayo.decidir([], []), {})
        self.assertEqual(ensayo.leer("decisiones.json"), {"permitidas": [], "vetar": ["0x12"]})

    def test_una_vigencia_solo_escribe_en_su_carpeta(self):
        """La dirección de una vigencia dice dónde se guardan sus ficheros: aquí y en la rama de las órdenes. Solo vale la suya."""
        ensayo.guardar("vigente.json", {"perfil": "local"})
        ensayo.guardar("red-local.json", {"perfil": {"dia": 3}, "contratos": {"liquidador": "0xaa"}})
        mock.patch.object(ensayo, "corre", return_value="").start()
        mock.patch.object(ensayo, "crudo", lambda r: "https://ejemplo.invalid/" + r).start()
        (TMP / "rara/publicar").mkdir(parents=True)
        (TMP / "rara/publicar/x").write_text("x")
        for carpeta, vale in {"vigencias/2": True, "vigencias/../2": False, "vigencias/2/..": False, "vigencias//2": False, "vigencias/dos": False}.items():
            a = {"v": 1, "red": "0xaa", "vigencia": {"numero": 2, "sha256": "ab", "direccion": f"https://ejemplo.invalid/{carpeta}/vigencia-2.json"},
                 "caduca": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(self.reloj + 9))}
            (TMP / "rara/accion.json").write_text(json.dumps(a))
            (ensayo.D / "decisiones.json").unlink(missing_ok=True)
            if vale:
                self.assertEqual(ensayo.decidir([str(TMP / "rara/accion.json")], []), {"vigencias/2/x": b"x"})
                continue
            with self.assertRaises(SystemExit) as x:
                ensayo.decidir([str(TMP / "rara/accion.json")], [])
            self.assertIn("no la permito", str(x.exception))
            self.assertFalse((ensayo.D / "decisiones.json").exists())

    def test_los_puestos_de_un_servidor_los_dice_la_cadena(self):
        llaves = {i: a["publicas"]["puestos"] for i, a in ensayo.altas().items()}
        sillas = [{"titular": llaves["abc"[n % 3]][str(n)]} for n in range(9)]
        sillas[8]["titular"] = "0x" + "e" * 40  # c ha perdido el puesto 9 y b tiene una llave para él, pero todavía no lo ocupa
        hay = ensayo.altas()
        hay["b"]["publicas"]["puestos"]["8"] = "0x" + "f" * 40
        mock.patch.object(ensayo, "altas", lambda: hay).start()
        run = mock.patch.object(ensayo.subprocess, "run", return_value=mock.Mock(stdout=json.dumps({"sillas": sillas}), returncode=0)).start()
        self.assertEqual({i: ensayo.suyos(i, "local") for i in "abc"}, {"a": [0, 3, 6], "b": [1, 4, 7], "c": [2, 5]})
        run.return_value = mock.Mock(stdout="", returncode=1)
        self.assertEqual(ensayo.suyos("c", "local"), [2, 5, 8])  # sin cadena, lo que diga servidores.json
        ensayo.guardar("vigente.json", {"perfil": "local"})
        mock.patch.object(ensayo, "fallos_fuera", lambda i, p: []).start()
        run.side_effect = lambda o, **k: mock.Mock(stdout=json.dumps({"sillas": sillas}) if o[1] == "silla" else "", returncode=0)
        with self.assertRaises(SystemExit) as x:
            ensayo.mirar()
        self.assertEqual([l for l in str(x.exception).splitlines() if "todavía no es de" in l], ["  el puesto 9 todavía no es de c: la cadena dice que lo ocupa otra llave. "
                         "O falta aprobar el relevo, o a c le faltan las suyas"])

    def test_la_copia_vale_mientras_un_puesto_cambia_de_servidor(self):
        hay = ensayo.altas()
        vieja = [paquete(i, a["publicas"]["puestos"]) for i, a in hay.items()]
        self.assertEqual(ensayo.no_cuadra({"codigo": CODIGO, "paquetes": vieja}, hay), "")
        c = json.loads(json.dumps(C))
        c["servidores"]["c"]["puestos"], c["servidores"]["d"] = [2], C["servidores"]["c"] | {"puestos": [5, 8]}
        mock.patch.object(ensayo, "conf", lambda: c).start()
        hay["d"] = {"publicas": {"puestos": {"5": "0x" + "d" * 40, "8": "0x" + "e" * 40}}}
        self.assertIn("no es la de los puestos", ensayo.no_cuadra({"codigo": CODIGO, "paquetes": vieja}, hay))  # le faltan las dos llaves nuevas
        self.assertEqual(ensayo.no_cuadra({"codigo": CODIGO, "paquetes": [*vieja, paquete("d", hay["d"]["publicas"]["puestos"])]}, hay), "")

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
        self.assertIn("c: va por la orden 1 y la última es la 3", str(x.exception))
        self.assertIn("caduca pronto", str(x.exception))

    def test_mirar_avisa_antes_de_que_un_servidor_se_llene(self):
        """Con la orden exacta que lo arregla, al 70 % y no cuando ya no contesta."""
        self.de_verdad.stop()
        m = {"disco": 23428, "disco_libre": 16000, "memoria": 955, "memoria_libre": 452}
        run = mock.patch.object(ensayo.subprocess, "run", lambda o, **k: mock.Mock(stdout=json.dumps({"maquina": m}) + "\ntime=… el registro", returncode=0)).start()
        self.addCleanup(mock.patch.stopall)
        c = json.loads(json.dumps(C))
        c["servidores"]["b"] |= {"empresa": "linode", "plan": "g6-nanode-1"}
        c["servidores"]["c"] |= {"empresa": "vultr", "plan": "vc2-1c-2gb"}
        mock.patch.object(ensayo, "conf", lambda: c).start()
        mock.patch.object(nube, "CONF", c).start()
        self.assertEqual([ensayo.lo_que_queda(i, "x") for i in "abc"], [[], [], []])
        self.assertIn("b usa el 32 % de su disco (23 GB) y el 53 % de su memoria (0.9 GB)", self.sale.getvalue())
        m["disco_libre"] = 7000
        for i, haz in {"a": "no se agranda con una orden", "b": "python3 despliegue/nube.py agrandar b g6-standard-1", "c": "python3 despliegue/nube.py agrandar c vc2-2c-4gb"}.items():
            [x] = ensayo.lo_que_queda(i, "x")
            self.assertIn(f"{i}: SE QUEDA SIN DISCO: usa el 70 % de su disco y le quedan 6.8 GB", x)
            self.assertTrue(x.split(". ")[-1].endswith(haz) or haz in x, x)
        m |= {"disco_libre": 16000, "memoria_libre": 250}
        self.assertIn("b: SE QUEDA SIN MEMORIA: usa el 74 % de su memoria", ensayo.lo_que_queda("b", "x")[0])
        m["disco_libre"] = 1000
        self.assertIn("SE QUEDA SIN DISCO NI MEMORIA", ensayo.lo_que_queda("b", "x")[0])
        # Y si ya no contesta, se acuerda de lo último que dijo.
        mock.patch.object(ensayo, "no_contesta", lambda u: "").start()
        m.clear()
        self.assertIn("no dice cuánto disco", ensayo.lo_que_queda("b", "x")[0])
        ensayo.no_contesta = lambda u: u + " no contesta"
        [x] = ensayo.lo_que_queda("b", "x")
        self.assertRegex(x, r"b: NO CONTESTA\. La última vez que contestó, el \d\d-\d\d a las \d\d:\d\d, usaba el 96 % de su disco y el 74 % de su memoria: se habrá quedado sin sitio\. Agrándalo ya")
        self.assertTrue(x.endswith("python3 despliegue/nube.py agrandar b g6-standard-1"), x)
        [x] = ensayo.lo_que_queda("a", "x")
        self.assertIn("hay que pasar sus puestos a un servidor mayor", x)
        ensayo.guardar("mirado.json", {"b": {"disco": 30, "memoria": 50, "s": 1}})
        for i, sabe in ("b", "usaba el 30 % de su disco"), ("c", "No se sabe cuánto disco"):
            [x] = ensayo.lo_que_queda(i, "x")
            self.assertIn(sabe, x)
            self.assertIn(f"Prueba a reiniciarlo: python3 despliegue/nube.py reiniciar {i}. Si no vuelve, agrándalo, por si se ha llenado", x)
        (ensayo.D / "mirado.json").unlink()
        # Los planes que recomienda son de los que la empresa agranda, y van de menos a más.
        self.assertEqual({e for e in nube.ESCALONES if hasattr(nube.EMPRESAS[e], "agrandar")}, {"vultr", "linode"})
        c["servidores"]["c"]["plan"] = nube.ESCALONES["vultr"][-1]
        self.assertEqual(nube.siguiente("c"), "")

    def test_mirar_avisa_si_nadie_podra_ensenar(self):
        """La red de una prueba cerrada nació sin esa parte: todo parecía bien y ningún puesto abría una carrera."""
        red = {"perfil": {"nombre": "ensayo-cerrado"}, "contratos": {"genesis": self.reloj - 60}}
        self.addCleanup((ensayo.D / "red-ensayo-cerrado.json").unlink)
        mesas = {"mesas": []}
        mock.patch.object(ensayo, "bajar", lambda u, plazo=30: json.dumps(mesas).encode()).start()

        def dice(**ensenar):
            ensayo.guardar("red-ensayo-cerrado.json", red | {"perfil": {"ensenar": ensenar}} if ensenar else red)
            return ensayo.sin_ensenar("ensayo-cerrado", ensayo.altas())
        self.assertIn("NO SE PAGA POR ENSEÑAR", dice())
        self.assertIn("NO SE PAGA POR ENSEÑAR", dice(parte=0, meta=1))
        self.assertEqual(dice(parte=700), "")  # acaba de empezar
        red["contratos"]["genesis"] -= 3600
        self.assertIn("ninguna puerta conoce una carrera", dice(parte=700))
        mesas["mesas"] = ["http://192.0.2.1:8080"]
        self.assertEqual(dice(parte=700), "")
        # Y «mirar» lo dice.
        ensayo.guardar("vigente.json", {"perfil": "ensayo-cerrado"})
        mock.patch.object(ensayo, "fallos_fuera", lambda i, p: []).start()
        mock.patch.object(ensayo, "no_contesta", lambda u: "").start()
        mock.patch.object(ensayo, "suyos", lambda i, p: ensayo.conf()["servidores"][i]["puestos"]).start()
        mock.patch.object(ensayo.subprocess, "run", return_value=mock.Mock(stdout="", stderr="", returncode=0)).start()
        dice()
        with self.assertRaises(SystemExit) as x:
            ensayo.mirar()
        self.assertIn("NO SE PAGA POR ENSEÑAR", str(x.exception))

    def test_la_direccion_de_repuesto_avisa_pero_no_frena(self):
        ensayo.guardar("vigente.json", {"perfil": "ensayo-publico"})
        ensayo.guardar("red-ensayo-publico.json", {"contratos": {"liquidador": "0xaa"}})
        mock.patch.object(ensayo, "base_orden", lambda: ({"v": 1}, {})).start()
        mock.patch.object(ensayo.subprocess, "run", return_value=mock.Mock(stdout="", stderr="a 1 de 3 no les llega", returncode=1)).start()
        otra, self.sin_numero = ensayo.bajar, True
        mock.patch.object(ensayo, "bajar", lambda u, p=30: b'{"red":{"contratos":{"liquidador":"0xAA"}}}' if u.endswith("/v1/red") else otra(u, p)).start()
        ensayo.orden([], [], "")
        self.assertEqual(len(self.dadas), 3)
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

    def precios(self): return dict.fromkeys((s["plan"] for s in C["servidores"].values()), 1)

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
        privadas(*ensayo.CLAVES)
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

    def test_sin_las_claves_privadas_no_nace_ningun_servidor(self):
        """Una máquina nace obedeciendo a tres claves para siempre: si nadie las tiene, no serviría para nada."""
        privadas("K1")
        self.addCleanup(privadas, *ensayo.CLAVES)
        with self.assertRaises(SystemExit) as x:
            ensayo.encender()
        self.assertIn("la parte privada de K2, K3", str(x.exception))
        self.assertEqual(ensayo.maquinas(), {})
        with contextlib.redirect_stdout(io.StringIO()) as sale:
            ensayo.claves()
        self.assertIn("aquí están las privadas de K1 en", sale.getvalue())
        self.assertIn("aquí NO está la parte privada de K2, K3", sale.getvalue())
        ensayo.encender(recuperar=True)  # al rehacer una perdida, K2 y K3 ya están guardadas en otro sitio
        self.assertEqual(sorted(ensayo.maquinas()), ["a", "b", "c"])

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


class Campanas(unittest.TestCase):
    def test_cada_campana_es_de_su_banco_y_de_su_modelo(self):
        hay = []
        for conf in ("servidores.json", "servidor-ensayo.json"):
            c = json.loads((AQUI / conf).read_text())
            for perfil, f in c["campanas"].items():
                hay.append(perfil)
                k, b = json.loads((RAIZ / f).read_text()), (RAIZ / c["bancos"][perfil]).read_bytes()
                l = [json.loads(x) for x in b.decode().splitlines()]
                self.assertEqual((k["banco"], k["n"], k["manifiesto"]), (ensayo.sha(b), len(l), ensayo.sha((RAIZ / c["manifiesto"]).read_bytes())), perfil)
                self.assertEqual(len({x["id"] for x in l}), len(l), perfil)
        self.assertEqual(sorted(hay), ["definitivo", "ensayo-cerrado", "ensayo-publico"])


class EnsayoPublico(unittest.TestCase):
    """El que va antes de la red de verdad: un servidor con los nueve puestos, la IA pequeña y las reglas del sorteo sacadas de la red creada (ENSAYO-PUBLICO.md)."""
    CONF = json.loads((AQUI / "servidor-ensayo.json").read_text())

    def setUp(self):
        self.addCleanup(mock.patch.stopall)
        ensayo.D.mkdir(parents=True, exist_ok=True)
        self.c = self.CONF | {"codigo_copia": C["codigo_copia"], "responsable": "Empresa de Prueba SL", "contacto": "hola@ejemplo.invalid", "programa": C["programa"]}
        mock.patch.object(ensayo, "conf", lambda: self.c).start()
        mock.patch.object(ensayo, "textos_sin_rellenar", lambda: []).start()
        mock.patch.object(ensayo, "maquinas", lambda: {"m": {"id": "m1"}}).start()
        puestos = {str(n): f"0x{n + 1:040x}" for n in range(9)}
        mock.patch.object(ensayo, "altas", lambda: {"m": {"id": "m1", "url": "https://m.prueba", "ip": "192.0.2.1", "pais": "ES", "publicas": {"clave_x": equis(1), "servicio": "0x" + "1" * 40, "puestos": puestos}}}).start()
        for f in (*ensayo.D.glob("copia-llaves-*.json"), *ensayo.D.glob("*ensayo-publico*.json"), ensayo.D / "regla.json"):
            f.unlink(missing_ok=True)
        ensayo.guardar("reiniciados.json", {"m": "m1"})
        ensayo.guardar("copia-llaves-1.json", {"codigo": CODIGO, "paquetes": [paquete("m", puestos)]})

    def test_nace_con_un_servidor_la_ia_pequena_y_tiempo_para_publicar(self):
        corre = mock.patch.object(ensayo, "corre", return_value="").start()
        ensayo.contratos("ensayo-publico", False)
        o = list(map(str, corre.call_args.args))
        tras = lambda x: o[o.index(x) + 1]
        self.assertEqual((o[1], tras("--perfil"), tras("--ia"), tras("--empieza-en")), ("desplegar", "ensayo-publico", self.c["ia"], "14"))
        self.assertEqual([pathlib.Path(x).name for x in tras("--trabajo").split(",")], ["ensayo-publico.json", "banco.jsonl"])
        self.assertIn("--solo-estimar", o)
        with self.assertRaises(SystemExit) as x:  # con la configuración de las redes cerradas no se crea por error
            self.c = C | {"responsable": "X", "contacto": "x@x"}
            ensayo.contratos("ensayo-publico", True)
        self.assertRegex(str(x.exception), "tienen que contestar|servidor-ensayo.json")

    def test_las_reglas_salen_de_la_red_creada(self):
        sin = dict(dias=14, semanas=7, lista="https://ejemplo.org/apuntados")
        with self.assertRaises(SystemExit) as x:
            ensayo.reglas(**sin)
        self.assertIn("primero hay que crear la red", str(x.exception))
        genesis = int(time.time()) + 100_000
        ensayo.guardar("red-ensayo-publico.json", {"perfil": {"dia": 12342}, "cuentas_empresa": ["0x" + "b" * 40, "0x" + "a" * 40], "contratos": {"genesis": genesis, "liquidador": "0x" + "AB" * 20}})
        dice = mock.patch.object(ensayo.subprocess, "run", return_value=mock.Mock(stderr="red silla: todavía no: la lista se cierra el …")).start()
        with contextlib.redirect_stdout(io.StringIO()) as s:
            ensayo.reglas(**sin)
        r = ensayo.leer("regla.json")
        self.assertEqual({k: r[k] for k in ("perfil", "desde", "dia", "semanas", "ensayo", "azar")}, {"perfil": "definitivo", "desde": genesis, "dia": 12342, "semanas": 7, "ensayo": "0x" + "ab" * 20, "azar": "drand"})
        self.assertEqual((r["corte"] - genesis, r["excluidas"]), (14 * 7 * 12342, ["0x" + "a" * 40, "0x" + "b" * 40]))
        self.assertGreaterEqual(r["espera"], 34 * 12342 + 86400)
        self.assertIn(ensayo.fecha(r["corte"] + r["espera"]), s.getvalue())
        for mal in ({"semanas": 2}, {"semanas": 15}, {"lista": ""}):
            with self.assertRaises(SystemExit):
                ensayo.reglas(**sin | mal)
        dice.return_value.stderr = "red silla: las reglas del sorteo no valen"
        with self.assertRaises(SystemExit) as x:
            ensayo.reglas(**sin)
        self.assertIn("no admite esas reglas", str(x.exception))
        self.assertFalse((ensayo.D / "regla.json").exists())
        # Cuando la red ya ha empezado no se pueden cambiar.
        ensayo.guardar("regla.json", r)
        with mock.patch.object(ensayo.time, "time", lambda: genesis + 10), self.assertRaises(SystemExit) as x:
            ensayo.reglas(**sin)
        self.assertIn("hacer trampa", str(x.exception))

    def cerrada(self, hace):
        """Las reglas del sorteo, con la lista cerrada hace esos segundos, después de catorce días."""
        corte = int(time.time()) - hace
        ensayo.guardar("regla.json", {"desde": corte - 14 * 7 * 12342, "corte": corte, "dia": 12342})
        self.addCleanup(lambda: (ensayo.D / "regla.json").unlink(missing_ok=True))

    def test_ningun_puesto_se_da_antes_de_cerrar_la_lista(self):
        """A quien tiene un puesto le toca un día abrir la carrera: con cuatro cuentas suyas se lleva casi todo lo de ese día, y acababa con tres puestos de la red de verdad. Y con tres de fuera antes de pagar el último día
        que cuenta, ese pago se puede parar, y sin él no hay lista."""
        quien, estado, fuera, puestos, c = "0x" + "c" * 40, {13: "espera", 12: "ventana"}, set(), list(range(9)), ensayo.conf()
        ensayo.guardar("vigente.json", {"perfil": "ensayo-publico"})
        mock.patch.object(ensayo, "bajar", lambda *a: json.dumps({"puestos": [{"silla": n, "en_linea": True, "empresa": n not in fuera} for n in range(9)],
                                                                  "epocas": [{"epoca": 15, "estado": "abierta"}, {"epoca": 14, "estado": "espera"}, *({"epoca": n, "estado": x} for n, x in estado.items())]}).encode()).start()
        mock.patch.object(ensayo, "conf", lambda: c | {"servidores": {"m": c["servidores"]["m"] | {"puestos": puestos}}}).start()
        escribe = mock.patch.object(ensayo, "escribir_cesion", side_effect=SystemExit("se escribe")).start()

        def dice(numero):
            (ensayo.D / f"puesto-{numero}.json").unlink(missing_ok=True)
            with self.assertRaises(SystemExit) as x:
                ensayo.ceder(numero, quien, [], "")
            return str(x.exception)
        (ensayo.D / "regla.json").unlink(missing_ok=True)
        self.assertIn("ensayo.py reglas", dice("9"))
        self.cerrada(hace=-60)
        self.assertRegex(dice("9"), "(?s)se cierra el .*los nueve puestos son nuestros.*cuentas suyas.*la nota")
        escribe.assert_not_called()
        self.cerrada(hace=1)
        self.assertEqual(dice("9"), "se escribe")
        fuera.add(8), puestos.remove(8)
        self.assertEqual(dice("8"), "se escribe")
        puestos.remove(7)  # ya anunciado, aunque todavía lo llevemos nosotros: el tercero no
        self.assertRegex(dice("7"), "(?s)ya se han dado dos puestos.*el último día que cuenta.*parar un pago")
        fuera.add(7)
        self.assertRegex(dice("7"), "ya se han dado dos puestos")
        self.assertEqual(dice("8"), "se escribe")  # si su dueño desaparece, ese sí se le puede dar a otra persona
        estado[13] = "sin_informe"  # el último día no lo cobra nadie, pero el de antes sigue por pagar
        self.assertRegex(dice("7"), "ya se han dado dos puestos")
        estado.update({12: "pagada"})
        self.assertEqual(dice("7"), "se escribe")
        estado.update({13: "pagada"})
        self.assertEqual(dice("7"), "se escribe")
        estado.clear()  # si no se sabe, no
        mock.patch.object(ensayo, "bajar", lambda *a: json.dumps({"puestos": [{"silla": n, "en_linea": True, "empresa": n not in fuera} for n in range(9)]}).encode()).start()
        self.assertRegex(dice("7"), "ya se han dado dos puestos")

    def test_un_puesto_pasa_a_una_persona_de_fuera(self):
        """Con los nueve puestos en un servidor nuestro, al apagarlo la red se pararía casi diez días. Por eso se dan antes, uno al día, cuando la lista del sorteo ya está cerrada."""
        quien, mudos, hechas = "0x" + "c" * 40, set(), []
        self.cerrada(hace=6 * 86400)
        mock.patch.object(ensayo, "bajar", lambda *a: json.dumps({"puestos": [{"silla": n, "en_linea": n + 1 not in mudos, "empresa": True} for n in range(9)], "epocas": [{"epoca": 20, "estado": "abierta"}, {"epoca": 13, "estado": "pagada"}]}).encode()).start()
        mock.patch.object(ensayo.time, "sleep", lambda _: None).start()
        guarda = mock.patch.object(ensayo, "guardar_conf").start()
        acepta = [True]
        f = ensayo.D / "puesto-9.json"
        self.addCleanup(lambda: f.unlink(missing_ok=True))
        f.unlink(missing_ok=True)
        caduca = time.strftime("%Y-%m-%dT%H:%M:%S+00:00", time.gmtime(time.time() + 86400))

        def corre(*o):
            hechas.append(("redacta", *map(str, o)))
            pathlib.Path(o[o.index("--salida") + 1]).write_text(json.dumps({"puesto": {"numero": 9, "entra": quien}, "caduca": caduca}))
            return "Hará esto" if acepta[0] else "Quien entra todavía no lo ha aceptado, y sin eso…"
        mock.patch.object(ensayo, "corre", corre).start()
        nuestros = [9]
        mock.patch.object(ensayo, "suyos", lambda i, perfil: list(range(nuestros[0]))).start()
        mock.patch.object(ensayo, "orden", lambda simulacros, firman, primero, permitir: hechas.append(("orden", [x.name for x in permitir]))).start()
        envios = iter([mock.Mock(returncode=1, stderr="firman 0 puestos y hacen falta 6"), mock.Mock(returncode=0, stdout="Anunciada. Se podrá hacer desde el 8-1")])
        mock.patch.object(ensayo.subprocess, "run", lambda o, **k: hechas.append(("envía", *o)) or next(envios)).start()

        def negado(dice, *o):
            with self.assertRaises(SystemExit) as x:
                ensayo.ceder(*o, [], "")
            self.assertIn(dice, str(x.exception))
            guarda.assert_not_called()
        ensayo.guardar("vigente.json", {})
        negado("todavía no hay red", "9", quien)
        ensayo.guardar("vigente.json", {"perfil": "ensayo-publico"})
        negado("di qué puesto", "10", quien)
        negado("di qué puesto", "9", None)
        mudos.add(7)
        negado("no contestan los puestos 7", "9", quien)
        acepta[0] = False
        negado("todavía no lo ha aceptado", "7", quien)  # el que no contesta sí se le puede dar a otra persona
        self.assertEqual([h[0] for h in hechas], ["redacta"])  # sin que lo acepte no se da ninguna orden
        self.assertFalse((ensayo.D / "puesto-7.json").exists())  # y la próxima vez se empieza de nuevo
        mudos.clear()
        hechas.clear()
        acepta[0] = True
        with contextlib.redirect_stdout(io.StringIO()) as s:
            ensayo.ceder("9", quien, [], "")
        self.assertEqual([h[0] for h in hechas], ["redacta", "orden", "envía", "envía"])  # la primera vez aún no habían firmado
        o = hechas[0]
        self.assertEqual((o[o.index("--numero") + 1], o[o.index("--entra") + 1], hechas[1][1]), ("9", quien, ["nueva-puesto-9.json"]))
        self.assertEqual(hechas[2][hechas[2].index("--paga") + 1], str(ensayo.S / "desplegador"))
        self.assertIn("Anunciada", s.getvalue())
        self.assertEqual(guarda.call_args.args[0]["servidores"]["m"]["puestos"], list(range(8)))  # mirar deja de buscarlo en el nuestro
        # Con cinco nuestros no llegan las firmas: dice qué tienen que hacer los demás. Al repetirla no escribe otra decisión, que no valdría con las firmas que ya tiene.
        f.unlink()
        guarda.reset_mock()
        hechas.clear()
        nuestros[0] = 5
        faltan = mock.Mock(returncode=1, stderr="red silla: firman 5 puestos y hacen falta 6. No se ha enviado nada")
        envios = iter([faltan, faltan, mock.Mock(returncode=0, stdout="Anunciada")])  # la segunda vez, la firma de fuera tarda un momento en verse
        with self.assertRaises(SystemExit) as x, contextlib.redirect_stdout(io.StringIO()):
            ensayo.ceder("9", quien, [], "")
        self.assertRegex(str(x.exception), r"(?s)quedan 5 puestos nuestros: tienen que firmar también 1 o más.*silla accion firmar puesto-9\.json --datos /var/lib/red.*repite esta misma orden")
        guarda.assert_not_called()
        with contextlib.redirect_stdout(io.StringIO()):
            ensayo.ceder("9", quien.upper().replace("0X", "0x"), [], "")
        self.assertEqual([h[0] for h in hechas], ["redacta", "orden", "envía", "envía", "envía"])
        guarda.assert_called_once()
        # Repetida más tarde, dice cómo ha quedado. Si la han vetado, el puesto sigue siendo nuestro y la próxima vez se escribe otra.
        nuestros[0] = 9
        for dicho, dice, quedan, sigue in (("Ya está hecha.", f"ya es de {quien}", list(range(8)), True), ("La han vetado: no se hará.", "no cambia de manos", list(range(9)), False),
                                           ("Nadie la hizo a tiempo y ya no vale.", "no cambia de manos", list(range(9)), False)):
            f.write_text(json.dumps({"puesto": {"numero": 9, "entra": quien}, "caduca": caduca}))
            envios = iter([mock.Mock(returncode=0, stdout=dicho)])
            with contextlib.redirect_stdout(io.StringIO()) as s:
                try:
                    ensayo.ceder("9", quien, [], "")
                except SystemExit as x:
                    print(x)
            self.assertIn(dice, s.getvalue())
            self.assertNotIn("será de", s.getvalue())
            self.assertEqual((guarda.call_args.args[0]["servidores"]["m"]["puestos"], f.exists()), (quedan, sigue))


class Copia(unittest.TestCase):
    def test_sin_codigo_de_copia_no_se_crea_ninguna_maquina(self):
        self.addCleanup(mock.patch.stopall)
        (ensayo.S / "servidores.json").unlink(missing_ok=True)
        emp = mock.Mock()
        emp.precios.return_value = {s["plan"]: 1 for s in C["servidores"].values()}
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
    def test_si_pasa_del_tope_no_se_crea_nada(self):
        c = {"servidores": {"a": {"empresa": "vultr", "plan": "p"}, "b": {"empresa": "linode", "plan": "q"}}, "tope_mes": 56}
        v, l = nube.EMPRESAS["vultr"], nube.EMPRESAS["linode"]
        with mock.patch.object(nube, "CONF", c), mock.patch.object(v, "precios", lambda: {"p": 40}, create=True), mock.patch.object(v, "crear", side_effect=AssertionError("no")), \
                mock.patch.object(nube, "leer", dict), mock.patch("builtins.print"):
            with mock.patch.object(l, "precios", lambda: {"q": 16}, create=True):
                nube.precio()
            with mock.patch.object(l, "precios", lambda: {"q": 16.01}, create=True), mock.patch.object(sys, "argv", ["nube.py", "crear", "a"]), self.assertRaises(SystemExit) as x:
                nube.main()
            self.assertIn("tope", str(x.exception))
            with mock.patch.object(l, "precios", lambda: {}, create=True), self.assertRaises(SystemExit) as x:
                nube.precio()
            self.assertIn("ya no ofrece q", str(x.exception))

    def test_agrandar_un_servidor_con_la_red_en_marcha(self):
        """El tope de gasto no lo impide sin decir qué hay que cambiar; y el plan nuevo queda apuntado, o la próxima vez que se cree uno saldría mal la cuenta."""
        self.addCleanup(mock.patch.stopall)
        f = TMP / "conf-agranda.json"
        c = {"servidores": {"a": {"empresa": "ovh", "plan": "o"}, "b": {"empresa": "linode", "plan": "chico"}}, "tope_mes": 40}
        f.write_text(json.dumps(c))
        pedido, reloj = [], [0]
        mock.patch.object(nube, "RUTA_CONF", f).start()
        mock.patch.object(nube.Ovh, "precios", lambda s: {"o": 30}).start()
        mock.patch.object(nube.Linode, "precios", lambda s: {"chico": 5, "medio": 10, "grande": 24.5}).start()
        mock.patch.object(nube, "pedir", lambda *a: pedido.append(a)).start()
        mock.patch.object(nube.time, "time", lambda: reloj[0]).start()
        mock.patch.object(nube.time, "sleep", lambda s: reloj.__setitem__(0, reloj[0] + s)).start()
        mock.patch.object(nube, "contesta", lambda u: not 20 <= reloj[0] < 90).start()  # se para a los 20 segundos y vuelve a los 90
        mock.patch.object(nube, "leer", lambda: {i: {"empresa": s["empresa"], "id": i, "ip": "192.0.2.1"} for i, s in c["servidores"].items()}).start()

        def manda(*a):
            with mock.patch.object(nube, "CONF", json.loads(f.read_text())), mock.patch.object(sys, "argv", ["nube.py", "agrandar", *a]), contextlib.redirect_stdout(io.StringIO()) as s:
                nube.main()
            return s.getvalue()
        for a, dice in ((("b", "grande"), "pon «tope_mes»: 55"), (("b", "ninguno"), "ya no ofrece ninguno"), (("a", "medio"), "en ovh no se hace con una orden"), (("b",), "uso:")):
            with self.assertRaises(SystemExit) as x:
                manda(*a)
            self.assertIn(dice, str(x.exception))
        self.assertEqual((pedido, json.loads(f.read_text())), ([], c))
        self.assertIn("ha estado 70 s sin contestar", manda("b", "medio"))
        self.assertEqual(pedido, [("POST", nube.Linode.base + "/b/resize", {"type": "medio", "migration_type": "warm", "allow_auto_disk_resize": True})])
        self.assertEqual(json.loads(f.read_text())["servidores"]["b"]["plan"], "medio")

    def test_reiniciar_uno_recien_creado(self):
        """Visto el 31-12-2026 con uno de Vultr: al crearlo todavía no tiene dirección, y reiniciarlo sin haberla mirado antes acababa en un error que no se entiende."""
        self.addCleanup(mock.patch.stopall)
        guardado = {"b": {"empresa": "linode", "id": "7", "ip": ""}}
        mock.patch.object(nube, "leer", lambda: json.loads(json.dumps(guardado))).start()
        mock.patch.object(nube, "guardar", guardado.update).start()
        mock.patch.object(nube, "CONF", C).start()
        mock.patch.object(nube.Linode, "ver", lambda s, i: ("", "provisioning")).start()
        hecho = []
        mock.patch.object(nube, "reiniciar", lambda i, s: hecho.append((i, s["ip"]))).start()
        mock.patch.object(sys, "argv", ["nube.py", "reiniciar", "b"]).start()
        with self.assertRaises(SystemExit) as x:
            nube.main()
        self.assertIn("b todavía no tiene dirección", str(x.exception))
        nube.Linode.ver = lambda s, i: ("192.0.2.7", "running")
        with contextlib.redirect_stdout(io.StringIO()):
            nube.main()
        self.assertEqual((hecho, guardado["b"]["ip"]), ([("b", "192.0.2.7")], "192.0.2.7"))

    def test_un_servidor_comprado_a_mano(self):
        """En OVH no hay orden que lo cree: se da una línea para pegar, y lleva dentro el mismo primer arranque que los demás."""
        self.addCleanup(mock.patch.stopall)
        guardado, dicho = {}, []
        mock.patch.object(nube, "leer", lambda: json.loads(json.dumps(guardado))).start()
        mock.patch.object(nube, "guardar", lambda e: (guardado.clear(), guardado.update(e))).start()
        mock.patch.object(nube, "CONF", {**C, "servidores": {"a": {**C["servidores"]["a"], "empresa": "ovh", "plan": "p"}}, "tope_mes": 12}).start()
        mock.patch.object(nube.Ovh, "precios", lambda s: {"p": 10.19}).start()
        mock.patch("builtins.print", lambda *a, **k: dicho.append(" ".join(map(str, a)))).start()

        def manda(*a):
            with mock.patch.object(sys, "argv", ["nube.py", *a]):
                nube.main()
        manda("crear", "a")
        linea = next(x for x in "\n".join(dicho).splitlines() if x.startswith("echo "))
        self.assertTrue(linea.split(" ", 2)[2].startswith("| base64 -d | gunzip | sudo bash && echo HECHO || echo NO HA SALIDO BIEN") and "'" not in linea and '"' not in linea)
        self.assertEqual(gzip.decompress(base64.b64decode(linea.split()[1])).decode(), nube.texto("a", guardado["a"]["codigo"]))
        self.assertLess(len(linea), 4096 - 262, "una ventana de órdenes corta las líneas de 4096 letras, y con las claves y las direcciones de verdad esta ocupa unas 262 más")
        for mala in ("10.0.0.1", "hola"):
            with self.assertRaises((SystemExit, ValueError)):
                manda("ip", "a", mala)
        manda("ip", "a", "51.38.1.2")
        self.assertEqual(guardado["a"]["ip"], "51.38.1.2")
        with mock.patch.object(nube, "contesta", lambda u: u == "https://51-38-1-2.nip.io"):
            self.assertEqual(nube.EMPRESAS["ovh"].ver("red-a"), ("51.38.1.2", "running"))
        with mock.patch.object(nube, "contesta", lambda u: False):
            self.assertEqual(nube.EMPRESAS["ovh"].ver("red-a"), ("51.38.1.2", "off"))

    def test_la_clave_de_cada_empresa_solo_va_a_su_empresa(self):
        van = []

        def abrir(r, timeout):
            van.append(r.get_header("Authorization"))
            x = mock.MagicMock()
            x.__enter__.return_value.read.return_value = b"{}"
            return x
        with tempfile.TemporaryDirectory() as d, mock.patch.object(nube, "SECRETOS", pathlib.Path(d)), mock.patch.object(nube.urllib.request, "urlopen", abrir):
            nube.pedir("GET", "https://api.vultr.com/v2/plans")
            (pathlib.Path(d) / "clave-vultr").write_text("una clave\n")
            for u in ("https://api.vultr.com/v2/plans", "https://api.linode.com/v4/x", "https://api.ovh.com/1.0/x", "https://api.vultr.com.otro.org/v2/plans"):
                nube.pedir("GET", u)
        self.assertEqual(van, [None, "Bearer una clave", None, None, None])

    def test_en_digitalocean_se_espera_a_que_acabe_lo_anterior(self):
        """Su documentación: con otra acción a medias, «locked» es cierto y la siguiente se rechaza con un 422."""
        pasos, ocupada = [], [True, True, False]

        def pedir(metodo, url, cuerpo=None):
            if metodo == "GET":
                return {"droplet": {"locked": ocupada.pop(0), "status": "off"}}
            self.assertEqual(ocupada, [], "se le pide otra cosa sin haber acabado la anterior")
            pasos.append(cuerpo["type"])
        with mock.patch.object(nube, "pedir", pedir), mock.patch.object(nube.time, "sleep", lambda s: None):
            nube.DigitalOcean().encender(7)
        self.assertEqual(pasos, ["power_on"])

    def test_en_una_cuenta_nueva_de_akamai(self):
        """Las abiertas desde el 9-4-2026 dan otra tarjeta de red si no se pide la de siempre, y sin describirla no crean nada. Y pueden tener un cortafuegos puesto para todo lo nuevo."""
        with mock.patch.object(nube, "pedir", return_value={"id": 7}) as p:
            self.assertEqual(nube.Linode().crear({"region": "r", "plan": "p", "imagen": "i"}, "#!/bin/bash", "red-b"), 7)
        c = p.call_args.args[2]
        self.assertEqual((c.get("interface_generation"), c.get("firewall_id")), ("legacy_config", -1))
        self.assertEqual(base64.b64decode(c["metadata"]["user_data"]), b"#!/bin/bash")

    def test_los_dos_guiones_apuntan_las_maquinas_en_el_mismo_sitio(self):
        """PASOS.md solo pide RED_SECRETOS. Lo que apunta nube.py al crear una máquina lo tiene que encontrar ensayo.py."""
        import subprocess
        e = {k: v for k, v in os.environ.items() if k != "RED_ESTADO"} | {"RED_SECRETOS": "/otro/sitio"}
        r = subprocess.run([sys.executable, "-B", "-c", "import ensayo, nube; print(nube.ESTADO, ensayo.S / 'servidores.json')"], cwd=AQUI, env=e, capture_output=True, text=True)
        self.assertEqual(r.stdout.split(), ["/otro/sitio/servidores.json"] * 2, r.stderr)
        # Y ese sitio no puede ser el de la configuración: al crear la primera máquina se mezclarían.
        r = subprocess.run([sys.executable, "-B", "nube.py", "estado"], cwd=AQUI, env=e | {"RED_CONF": str(TMP / "conf.json"), "RED_ESTADO": str(TMP / "." / "conf.json")}, capture_output=True, text=True)
        self.assertEqual((r.returncode, "en otro fichero" in r.stderr), (1, True), r.stderr)

    def test_al_reiniciar_se_ve_lo_que_pide_mientras_espera(self):
        """Con OVH hay que pulsar un botón en su página. Si el aviso saliera al final, nadie lo pulsaría."""
        import subprocess
        with tempfile.TemporaryDirectory() as d:
            d = pathlib.Path(d)
            (d / "servidores.json").write_text(json.dumps({"a": {"id": 1}}))
            (d / "conf.json").write_text(json.dumps({"servidores": {"a": {}}}))
            (d / "nube.py").write_text("import pathlib, sys, time\nprint('Pulsa ahora «Reiniciar»', flush=True)\nfor _ in range(60):\n    if pathlib.Path(__file__).with_name('pulsado').exists(): sys.exit(0)\n    time.sleep(.1)\nsys.exit('nadie lo ha pulsado')\n")
            p = subprocess.Popen([sys.executable, "-B", "-c", f"import ensayo, pathlib; ensayo.AQUI = pathlib.Path({str(d)!r}); ensayo.reiniciar()"], cwd=AQUI, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
                                 env=os.environ | {"RED_SECRETOS": str(d), "RED_CONF": str(d / "conf.json")})
            self.assertIn("Pulsa ahora", p.stdout.readline())
            (d / "pulsado").touch()
            resto = p.communicate(timeout=20)[0]
            self.assertEqual(p.returncode, 0, resto)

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
