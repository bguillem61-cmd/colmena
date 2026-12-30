// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Registro} from "../src/Registro.sol";
import {Base} from "./Base.sol";

contract RegistroTest is Base {
    Registro registro;

    function setUp() public {
        _desplegar(1800, 1000);
        registro = new Registro(address(fondo));
    }

    function _anunciar(address quien, bytes32 clave, string memory dominio) private {
        vm.prank(quien);
        registro.anunciar(clave, dominio);
    }

    function test_enlace() public view {
        assertEq(registro.FONDO(), address(fondo));
    }

    function test_necesita_un_fondo_de_verdad() public {
        vm.expectRevert();
        new Registro(cualquiera);
        vm.expectRevert();
        new Registro(address(moneda));
    }

    function test_anunciar_caduca_y_se_renueva() public {
        address ana = _persona("ana");
        vm.expectEmit(address(registro));
        emit Registro.Anunciado(ana, "clave", "puerta.ejemplo.org", uint40(block.timestamp + 90 * DIA));
        _anunciar(ana, "clave", "puerta.ejemplo.org");
        (Registro.Anuncio[] memory l, uint256 total) = registro.pagina(0, 10);
        assertEq(total, 1);
        assertEq(l.length, 1);
        assertEq(l[0].quien, ana);
        assertEq(l[0].clave, "clave");
        assertEq(l[0].dominio, "puerta.ejemplo.org");
        assertEq(l[0].caduca, block.timestamp + 90 * DIA);

        vm.warp(block.timestamp + 90 * DIA - 1);
        (l,) = registro.pagina(0, 10);
        assertEq(l.length, 1);
        vm.warp(block.timestamp + 1);
        (l, total) = registro.pagina(0, 10);
        assertEq(l.length, 0, "a los 90 DIA ya no sale");
        assertEq(total, 1);

        _anunciar(ana, "otra", ""); // renovar cambia la misma entrada, no crea otra
        (l, total) = registro.pagina(0, 10);
        assertEq(total, 1);
        assertEq(l[0].clave, "otra");
        assertEq(l[0].dominio, "");
    }

    function test_clave_vacia_no() public {
        vm.expectRevert(Registro.ClaveVacia.selector);
        registro.anunciar(0, "");
    }

    function test_retirar_solo_lo_propio() public {
        address[4] memory p = [_persona("a"), _persona("b"), _persona("c"), _persona("d")];
        for (uint256 i; i < 4; ++i) {
            _anunciar(p[i], bytes32(i + 1), "");
        }
        vm.prank(cualquiera);
        vm.expectRevert(Registro.SinAnuncio.selector);
        registro.retirar();
        vm.prank(p[1]);
        registro.retirar(); // de en medio
        vm.prank(p[1]);
        vm.expectRevert(Registro.SinAnuncio.selector);
        registro.retirar();
        _comprobar(p[0], p[3], p[2]);
        _anunciar(p[3], "nueva", ""); // la que cambió de sitio se sigue encontrando
        vm.prank(p[2]);
        registro.retirar(); // la última
        vm.prank(p[0]);
        registro.retirar();
        (Registro.Anuncio[] memory l, uint256 total) = registro.pagina(0, 10);
        assertEq(total, 1);
        assertEq(l[0].quien, p[3]);
        assertEq(l[0].clave, "nueva");
        vm.prank(p[3]);
        registro.retirar();
        (, total) = registro.pagina(0, 10);
        assertEq(total, 0);
        _anunciar(p[1], "vuelve", "");
        (l,) = registro.pagina(0, 10);
        assertEq(l[0].quien, p[1]);
    }

    function _comprobar(address a, address b, address c) private view {
        (Registro.Anuncio[] memory l, uint256 total) = registro.pagina(0, 10);
        assertEq(total, 3);
        assertEq(l[0].quien, a);
        assertEq(l[1].quien, b);
        assertEq(l[2].quien, c);
    }

    function test_paginas() public {
        for (uint256 i; i < 7; ++i) {
            if (i == 3) vm.warp(block.timestamp + 50 * DIA);
            _anunciar(_trabajador(i), bytes32(i + 1), "");
        }
        _pagina(0, 3, 0, 3);
        _pagina(3, 3, 3, 6);
        _pagina(6, 3, 6, 7);
        _pagina(7, 3, 0, 0);
        _pagina(100, 3, 0, 0);
        _pagina(0, 0, 0, 0);
        _pagina(2, type(uint256).max, 2, 7);
        _pagina(type(uint256).max, type(uint256).max, 0, 0);
        vm.warp(block.timestamp + 45 * DIA); // caducan los tres primeros
        _pagina(0, 3, 0, 0);
        _pagina(0, 5, 3, 5);
        _pagina(2, 100, 3, 7);
    }

    function _pagina(uint256 desde, uint256 n, uint256 primero, uint256 fin) private view {
        (Registro.Anuncio[] memory l, uint256 total) = registro.pagina(desde, n);
        assertEq(total, 7);
        assertEq(l.length, fin - primero);
        for (uint256 i; i < l.length; ++i) {
            assertEq(uint256(l[i].clave), primero + i + 1);
        }
    }

    function test_avisos() public {
        _anunciar(cualquiera, "clave", "");
        vm.expectEmit(address(registro));
        emit Registro.Retirado(cualquiera);
        vm.prank(cualquiera);
        registro.retirar();
        vm.expectEmit(address(registro));
        emit Registro.Aprobado("motor", "resumen", "https://ejemplo.org/motor");
        vm.prank(address(fondo));
        registro.aprobar("motor", "resumen", "https://ejemplo.org/motor");
    }

    function test_aprobar_por_el_fondo() public {
        _porElFondo(
            address(registro),
            abi.encodeCall(registro.aprobar, ("modelo", sha256("fichero"), "https://ejemplo.org/modelo")),
            "aprobar"
        );
        (bytes32 resumen, uint40 cuando, string memory uri) = registro.aprobado("modelo");
        assertEq(resumen, sha256("fichero"));
        assertEq(cuando, block.timestamp);
        assertEq(uri, "https://ejemplo.org/modelo");
    }

    function _aprobar(bytes32 que, bytes32 resumen, string memory uri) private {
        vm.prank(address(fondo));
        registro.aprobar(que, resumen, uri);
    }

    function _aprobado(bytes32 que, bytes32 resumen, uint256 cuando, string memory uri) private view {
        (bytes32 r, uint40 c, string memory u) = registro.aprobado(que);
        assertEq(r, resumen);
        assertEq(c, cuando);
        assertEq(u, uri);
    }

    /// La hora es la del bloque en que se ejecuta. Cada cosa se aprueba una sola vez: ni se pisa ni se repite, tampoco con lo
    /// mismo.
    function test_cada_cosa_se_aprueba_una_vez_y_guarda_su_hora() public {
        string memory largo = "https://ejemplo.org/un-nombre-que-no-cabe-en-treinta-y-dos-letras";
        _aprobado("modelo/1", 0, 0, ""); // nunca aprobado
        uint256 t = block.timestamp;
        _aprobar("modelo/1", "uno", largo);
        uint256[3] memory momentos = [t, t + 1, t + 99999];
        for (uint256 i; i < 3; ++i) {
            vm.warp(momentos[i]);
            vm.startPrank(address(fondo));
            vm.expectRevert(Registro.YaAprobado.selector);
            registro.aprobar("modelo/1", "dos", "b");
            vm.expectRevert(Registro.YaAprobado.selector);
            registro.aprobar("modelo/1", "uno", largo);
            vm.stopPrank();
            _aprobado("modelo/1", "uno", t, largo);
        }
        _aprobar("modelo/2", "dos", "b");
        _aprobado("modelo/1", "uno", t, largo);
        _aprobado("modelo/2", "dos", t + 99999, "b");

        // Aunque no traiga ni resumen ni dirección, queda aprobada: lo que cuenta es la hora.
        _aprobar("vacia", 0, "");
        _aprobado("vacia", 0, t + 99999, "");
        vm.prank(address(fondo));
        vm.expectRevert(Registro.YaAprobado.selector);
        registro.aprobar("vacia", "uno", "a");
        _aprobado("nada", 0, 0, "");

        // Quien no es el Fondo no puede ni probar.
        vm.expectRevert(Registro.NoAutorizado.selector);
        registro.aprobar("modelo/1", "uno", largo);
    }

    // ------------------------------------------------------------ dominios

    function test_dominios_buenos() public {
        string[10] memory buenos = [
            "a0z9.az",
            "z0-9a.zz0",
            "",
            "ejemplo.org",
            "puerta.ejemplo.org",
            "a-b.c--d.e1",
            "xn--eam-hoa.es",
            "1.2.3.a4",
            "9.ejemplo.org",
            "a.b"
        ];
        for (uint256 i; i < buenos.length; ++i) {
            _anunciar(cualquiera, "clave", buenos[i]);
        }
        _anunciar(cualquiera, "clave", string.concat(_letras(251), ".a"));
    }

    /// Una dirección numérica señalaría la casa de alguien para siempre: no cabe de ninguna forma.
    function test_dominios_malos() public {
        string[27] memory malos = [
            "a`b.org",
            "a{b.org",
            "a/b.org",
            "a:b.org",
            "192.168.1.1",
            "8.8.8.8",
            "127.1",
            "0x7f.0x1",
            "0177.0.0.01",
            "2130706433",
            "0x7f000001",
            "::1",
            "[2001:db8::1]",
            "2001:db8::1",
            "1.2.3.4.",
            "localhost",
            "https://ejemplo.org",
            "ejemplo.org/ruta",
            "ejemplo.org:8443",
            "Ejemplo.org",
            ".ejemplo.org",
            "ejemplo..org",
            "-ejemplo.org",
            "ejemplo-.org",
            "ejemplo.org-",
            "ejem plo.org",
            unicode"compañía.es"
        ];
        for (uint256 i; i < malos.length; ++i) {
            vm.expectRevert(Registro.DominioInvalido.selector);
            registro.anunciar("clave", malos[i]);
        }
        string memory largo = string.concat(_letras(252), ".a");
        vm.expectRevert(Registro.DominioInvalido.selector);
        registro.anunciar("clave", largo);
    }

    /// LÍMITE CONOCIDO. Hay nombres públicos que llevan una dirección dentro. El contrato no puede saberlo.
    function test_un_nombre_puede_llevar_una_direccion_dentro() public {
        registro.anunciar("clave", "203-0-113-7.ejemplo.org");
    }

    /// Altas, bajas y caducidades al azar, comparadas con una lista simple: las páginas juntas dan justo lo vigente.
    /// forge-config: default.fuzz.runs = 300
    function testFuzz_las_paginas_dan_justo_lo_vigente(uint256 azar) public {
        uint256[8] memory caduca;
        for (uint256 i; i < 40; ++i) {
            uint256 r = uint256(keccak256(abi.encode(azar, i)));
            uint256 q = r % 8;
            vm.prank(address(uint160(0x1000 + q)));
            if ((r >> 8) % 4 == 0) {
                (bool bien,) = address(registro).call(abi.encodeCall(registro.retirar, ()));
                assertEq(bien, caduca[q] != 0);
                caduca[q] = 0;
            } else {
                registro.anunciar(bytes32(r | 1), "");
                caduca[q] = block.timestamp + 90 * DIA;
            }
            vm.warp(block.timestamp + (r >> 16) % (30 * DIA));
        }
        uint256 vigentes;
        for (uint256 q; q < 8; ++q) {
            if (caduca[q] > block.timestamp) ++vigentes;
        }
        uint256 n = 1 + (azar >> 32) % 9;
        for (uint256 desde;; desde += n) {
            (Registro.Anuncio[] memory l, uint256 total) = registro.pagina(desde, n);
            for (uint256 i; i < l.length; ++i) {
                uint256 q = uint160(l[i].quien) - 0x1000;
                assertEq(l[i].caduca, caduca[q]);
                caduca[q] = 0; // nadie sale dos veces
                --vigentes;
            }
            if (desde + n >= total) break;
        }
        assertEq(vigentes, 0);
    }

    function _letras(uint256 n) private pure returns (string memory) {
        bytes memory b = new bytes(n);
        for (uint256 i; i < n; ++i) {
            b[i] = "a";
        }
        return string(b);
    }

    /// Solo cifras, puntos, dos puntos, corchetes y letras hexadecimales tras cifra: nada de eso pasa.
    function testFuzz_ninguna_ipv4(uint8 a, uint8 b, uint8 c, uint8 d) public {
        string memory ip = string.concat(vm.toString(a), ".", vm.toString(b), ".", vm.toString(c), ".", vm.toString(d));
        vm.expectRevert(Registro.DominioInvalido.selector);
        registro.anunciar("clave", ip);
    }
}
