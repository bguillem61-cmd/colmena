// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Address} from "@openzeppelin/contracts/utils/Address.sol";
import {IERC20Errors} from "@openzeppelin/contracts/interfaces/draft-IERC6093.sol";
import {Boveda} from "../src/Boveda.sol";
import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Base} from "./Base.sol";
import {CarteraDeContrato} from "./Moneda.t.sol";

/// @dev Tabla completa: {enviar, dar permiso, gastar un permiso, enviar con firma, destruir} x {moneda que nace abierta,
/// ensayo, ensayo terminado, moneda cerrada, la misma ya abierta} x {persona, Caja, Bóveda, Fondo, empresa}.
contract TablaTest is Base {
    enum Modo {
        Normal,
        Ensayo,
        Terminado,
        Cerrada, // en el último segundo antes de la apertura que ha anunciado la empresa
        Abierta // un segundo después
    }

    address[6] cuentas; // 0 persona, 1 Caja, 2 Bóveda, 3 Fondo, 4 empresa, 5 otra persona
    uint256 numero;
    uint256 casos;

    function _preparar(Modo modo) private {
        bool ensayo = modo == Modo.Ensayo || modo == Modo.Terminado;
        _desplegar(1800, ensayo ? 180 * 48 : 0, modo >= Modo.Cerrada ? 365 : 0);
        empresa = _persona("empresa");
        cuentas = [_persona("ana"), address(caja), address(boveda), address(fondo), empresa, _persona("berto")];
        for (uint256 i; i < 6; ++i) {
            deal(address(moneda), cuentas[i], 1000e18, true);
        }
        vm.warp(modo == Modo.Terminado ? moneda.FIN() : GENESIS + 1);
        if (modo < Modo.Cerrada) return;
        _anunciarApertura();
        vm.warp(moneda.apertura() - (modo == Modo.Cerrada ? 1 : 0));
    }

    /// Hace la llamada, comprueba que sale lo esperado y que, si falla, no se mueve nada.
    function _probar(address quien, bytes memory datos, address de, address a, bool esperado, string memory caso)
        private
    {
        uint256 antesDe = moneda.balanceOf(de);
        uint256 antesA = moneda.balanceOf(a);
        uint256 foto = vm.snapshotState();
        vm.prank(quien);
        (bool bien,) = address(moneda).call(datos);
        assertEq(bien, esperado, caso);
        uint256 mueve = esperado && de != a && bytes4(datos) != moneda.approve.selector ? 5 : 0;
        assertEq(moneda.balanceOf(de), antesDe - mueve, caso);
        assertEq(moneda.balanceOf(a), antesA + mueve, caso);
        vm.revertToState(foto);
        ++casos;
    }

    function _tabla(Modo modo) private {
        _preparar(modo);
        bool abierta = modo == Modo.Normal || modo == Modo.Abierta;
        for (uint256 i; i < 6; ++i) {
            for (uint256 j; j < 6; ++j) {
                string memory caso =
                    string.concat(" modo ", vm.toString(uint256(modo)), ": ", vm.toString(i), "->", vm.toString(j));
                // La única regla: cerrada, y en un ensayo vivo, uno de los dos lados es la Caja.
                bool vale = abierta || (modo != Modo.Terminado && (i == 1 || j == 1));
                _enviar(cuentas[i], cuentas[j], vale, caso);
                // Dar permiso: solo con la moneda abierta, y nunca el Fondo.
                _permisos(cuentas[i], cuentas[j], abierta && i != 3, caso);
                // Solo puede firmar quien tiene clave: personas y empresa. Los contratos, nunca.
                _conFirma(cuentas[i], cuentas[j], vale, i == 0 || i >= 4, caso);
            }
            _destruir(cuentas[i]);
        }
        assertEq(casos, 36 * 5);
    }

    function _enviar(address de, address a, bool vale, string memory caso) private {
        _probar(de, abi.encodeCall(moneda.transfer, (a, 5)), de, a, vale, string.concat("enviar", caso));
    }

    function _permisos(address de, address a, bool vale, string memory caso) private {
        _probar(de, abi.encodeCall(moneda.approve, (a, 5)), de, a, vale, string.concat("dar permiso", caso));
        bytes memory gastar = abi.encodeCall(moneda.transferFrom, (de, a, 5));
        _probar(cualquiera, gastar, de, a, false, string.concat("gastar sin permiso", caso));
        if (!vale) {
            // Ni siquiera moviendo cero monedas.
            gastar = abi.encodeCall(moneda.transferFrom, (de, a, 0));
            _probar(cualquiera, gastar, de, a, false, string.concat("gastar cero", caso));
            return;
        }
        uint256 foto = vm.snapshotState();
        vm.prank(de);
        moneda.approve(cualquiera, 5);
        _probar(cualquiera, gastar, de, a, true, string.concat("gastar con permiso", caso));
        vm.revertToState(foto);
        ++casos; // volver a la foto también borra la cuenta hecha dentro
    }

    function _conFirma(address de, address a, bool vale, bool tieneClave, string memory caso) private {
        bytes32 n = bytes32(++numero);
        uint256 fin = block.timestamp + 900;
        bytes32 resumen = _resumenTransferencia(moneda, de, a, 5, 0, fin, n);
        bytes memory f = _firma(tieneClave ? de : cuentas[0], resumen);
        bytes memory datos = abi.encodeCall(moneda.transferWithAuthorization, (de, a, 5, 0, fin, n, f));
        _probar(cualquiera, datos, de, a, vale && tieneClave, string.concat("enviar con firma", caso));
    }

    /// Destruir lo propio se puede siempre: ni mueve ni crea nada.
    function _destruir(address de) private {
        uint256 saldo = moneda.balanceOf(de);
        uint256 total = moneda.totalSupply();
        vm.prank(de);
        moneda.burn(5);
        assertEq(moneda.balanceOf(de), saldo - 5);
        assertEq(moneda.totalSupply(), total - 5);
    }

    function test_tabla_moneda_normal() public {
        _tabla(Modo.Normal);
    }

    function test_tabla_ensayo() public {
        _tabla(Modo.Ensayo);
    }

    function test_tabla_ensayo_terminado() public {
        _tabla(Modo.Terminado);
    }

    function test_tabla_moneda_cerrada() public {
        _tabla(Modo.Cerrada);
    }

    function test_tabla_moneda_ya_abierta() public {
        _tabla(Modo.Abierta);
    }
}

/// @dev En un ensayo ninguna moneda que haya tenido una persona llega a otra.
contract EnsayoTest is Base {
    address ana;
    address berto;

    function setUp() public {
        _desplegar(1800, 180 * 48);
        ana = _persona("ana");
        berto = _persona("berto");
    }

    function test_ni_enviando_ni_firmando() public {
        _ganar(ana, 1e18);
        vm.prank(ana);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        moneda.transfer(berto, 1);
        vm.prank(ana);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        moneda.transfer(berto, 0);
        vm.prank(ana);
        vm.expectRevert(Moneda.PermisoProhibido.selector);
        moneda.approve(berto, 1);
        vm.prank(ana);
        vm.expectRevert(Moneda.PermisoProhibido.selector);
        moneda.approve(address(caja), 1);
        // Una autorización firmada con mucho plazo no despierta nunca, ni antes ni después de FIN.
        bytes memory f = _autorizacion(ana, berto, 1, 0, type(uint256).max, "n");
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        moneda.transferWithAuthorization(ana, berto, 1, 0, type(uint256).max, "n", f);
        vm.warp(moneda.FIN() + 3650 days);
        vm.expectRevert(Moneda.EnsayoTerminado.selector);
        moneda.transferWithAuthorization(ana, berto, 1, 0, type(uint256).max, "n", f);
    }

    /// Una cartera de contrato puede ganar y gastar, pero sus monedas tampoco llegan a otra persona.
    function test_ni_a_traves_de_un_contrato() public {
        CarteraDeContrato c = new CarteraDeContrato(ana);
        _ganar(address(c), 1e18);
        _ganar(ana, 1e18);
        vm.prank(ana);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        moneda.transfer(address(c), 1);
        vm.prank(ana);
        vm.expectRevert("fallo");
        c.llamar(address(moneda), abi.encodeCall(moneda.transfer, (berto, 1)));
        vm.prank(ana);
        vm.expectRevert("fallo");
        c.llamar(address(moneda), abi.encodeCall(moneda.approve, (berto, 1)));
        vm.prank(ana);
        c.llamar(address(moneda), abi.encodeCall(moneda.transfer, (address(caja), 1)));
        assertEq(moneda.cargado(address(c)), 1);
    }

    /// Un permiso no puede existir; y aunque existiera por arte de magia, no serviría entre personas.
    function test_ni_con_un_permiso_falsificado() public {
        _ganar(ana, 1e18);
        bytes32 hueco = keccak256(abi.encode(berto, keccak256(abi.encode(ana, uint256(1)))));
        vm.store(address(moneda), hueco, bytes32(type(uint256).max));
        assertEq(moneda.allowance(ana, berto), type(uint256).max);
        vm.prank(berto);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        moneda.transferFrom(ana, berto, 1);
    }

    /// El Fondo no puede pagar a nadie ni hacer de intermediario, ni con las 9 firmas y su plazo cumplido.
    function test_ni_a_traves_del_fondo() public {
        _ganar(ana, 1e18);
        vm.prank(ana);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        moneda.transfer(address(fondo), 1);

        bytes[3] memory intentos = [
            abi.encodeCall(moneda.transfer, (berto, 1)),
            abi.encodeCall(moneda.approve, (berto, 1)),
            abi.encodeCall(moneda.transferFrom, (ana, berto, 1))
        ];
        bytes[3] memory motivos = [
            abi.encodeWithSelector(Moneda.TodaviaCerrada.selector),
            abi.encodeWithSelector(Moneda.PermisoProhibido.selector),
            abi.encodeWithSelector(IERC20Errors.ERC20InsufficientAllowance.selector, address(fondo), 0, 1)
        ];
        for (uint256 i; i < 3; ++i) {
            Liquidador.Accion memory a = _accion(address(moneda), intentos[i], bytes32(i + 1));
            _programar(a, TODAS);
            vm.warp(block.timestamp + 7 * DIA);
            vm.expectRevert(motivos[i]);
            fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        }
        // Lo único que puede hacer con sus monedas es recargar o destruirlas.
        _porElFondo(address(moneda), abi.encodeCall(moneda.transfer, (address(caja), 5)), "recargar");
        assertEq(moneda.cargado(address(fondo)), 5);
        _porElFondo(address(moneda), abi.encodeCall(moneda.burn, (5)), "destruir");
    }

    /// Lo que ana recarga se destruye entero cuando se declara usado: a berto le llegan solo monedas nuevas.
    function test_ni_a_traves_de_la_caja() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        uint256 total = moneda.totalSupply();
        assertEq(caja.quemaDe(1, v), v);

        // Con las cuentas bien hechas.
        _pagarEpoca(1, 1e18, v, _uno(berto, 17e18, 0));
        assertEq(moneda.balanceOf(berto), 17e18, "solo lo nuevo");
        assertEq(moneda.totalSupply(), total + 20e18 - v, "lo usado ya no existe");
        assertEq(caja.disponible(), 0);
        assertEq(caja.comprometido(), 0);
    }

    /// Ni aunque nueve sillas firmen que a berto le toca lo que pagó ana: el bote no lo tiene.
    function test_ni_con_cuentas_falsas_de_las_nueve_sillas() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(1, _uno(berto, 17e18, v));
        _madurar(1);
        _publicar(_informe(1, 1e18, v, raiz), TODAS);
        _finalizar();
        vm.expectRevert(); // resta por debajo de cero: el bote de la época son 17e18
        caja.cobrar(c);
        (, uint256 resto) = caja.epocas(1);
        assertEq(resto, 17e18);
        assertEq(moneda.balanceOf(berto), 0);
    }

    /// Lo recargado que nunca se declara usado se queda quieto: no hay devolución ni barrido.
    function test_lo_recargado_no_vuelve() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        assertEq(caja.disponible(), v);
        _pagarEpoca(1, 1e18, 0, _uno(berto, 17e18, 0));
        assertEq(caja.disponible(), v);
        assertEq(moneda.balanceOf(berto), 17e18);
    }

    function testFuzz_lo_que_recibe_la_gente_es_solo_lo_nuevo(uint256 u, uint256 recarga, uint256 uso, uint256 parte)
        public
    {
        uint256 v = _ganar(ana, 1e18);
        recarga = bound(recarga, 0, v);
        uso = bound(uso, 0, recarga);
        _madurar(1);
        u = bound(u, 1, moneda.presupuesto(1));
        parte = bound(parte, 0, 17 * u);
        vm.prank(ana);
        moneda.transfer(address(caja), recarga);
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(berto, parte, 0);
        p[1] = Pago(cualquiera, 17 * u - parte, 0);
        _pagarEpoca(1, u, uso, p);
        assertEq(moneda.balanceOf(berto) + moneda.balanceOf(cualquiera), 17 * u);
        assertEq(moneda.balanceOf(ana), v - recarga);
        assertEq(moneda.totalSupply(), moneda.acunado() - uso);
        assertEq(caja.disponible(), recarga - uso);
    }

    /// La parte de la empresa no sale nunca de la Bóveda en un ensayo.
    function test_la_empresa_no_cobra_en_un_ensayo() public {
        _ganar(ana, 1e18);
        uint256 llegada = block.timestamp;
        vm.warp(llegada + 365 * DIA);
        assertEq(boveda.liberable(), 2e18);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        boveda.liberar();
        vm.warp(moneda.FIN());
        vm.expectRevert(Moneda.EnsayoTerminado.selector);
        boveda.liberar();
        assertEq(moneda.balanceOf(empresa), 0);
    }

    // ------------------------------------------------------------ fecha final

    function test_en_la_fecha_final_se_para_todo() public {
        (Caja.Cobro[] memory sinCobrar, bytes32 raiz) = _cobros(0, _uno(ana, 17e18, 0));
        _madurar(0);
        _publicar(_informe(0, 1e18, 0, raiz), SEIS);
        _finalizar();
        uint256 v = _ganar(berto, 1e18);

        // Último segundo: todo funciona.
        vm.warp(moneda.FIN() - 1);
        uint256 foto = vm.snapshotState();
        caja.cobrar(sinCobrar);
        vm.prank(berto);
        moneda.transfer(address(caja), 1);
        vm.revertToState(foto);

        // Un segundo después, nada se mueve.
        vm.warp(moneda.FIN());
        vm.expectRevert(Moneda.EnsayoTerminado.selector);
        caja.cobrar(sinCobrar);
        vm.prank(berto);
        vm.expectRevert(Moneda.EnsayoTerminado.selector);
        moneda.transfer(address(caja), 1);
        vm.prank(address(liq));
        vm.expectRevert(Moneda.EnsayoTerminado.selector);
        moneda.acunar(5, 1);
        vm.prank(berto);
        moneda.burn(v);
        assertEq(moneda.balanceOf(berto), 0);
    }

    /// Un informe que llega tarde a la fecha final se pierde: no crea nada.
    function test_informe_pendiente_en_la_fecha_final_se_pierde() public {
        uint32 ultima = uint32((moneda.FIN() - GENESIS) / (7 * DIA)) - 6;
        (, bytes32 raiz) = _cobros(ultima, _uno(ana, 17e18, 0));
        _madurar(ultima);
        vm.warp(moneda.FIN() - 3 * DIA - 1);
        _publicar(_informe(ultima, 1e18, 0, raiz), SEIS);
        uint256 foto = vm.snapshotState();
        vm.warp(block.timestamp + 3 * DIA); // FIN - 1
        liq.finalizar();
        assertEq(moneda.acunado(), 20e18);
        vm.revertToState(foto);
        vm.warp(moneda.FIN());
        vm.expectRevert(Moneda.EnsayoTerminado.selector);
        liq.finalizar();
        assertEq(moneda.acunado(), 0);
    }
}
