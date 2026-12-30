// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {IERC1271} from "@openzeppelin/contracts/interfaces/IERC1271.sol";
import {Boveda} from "../../src/Boveda.sol";
import {Caja} from "../../src/Caja.sol";
import {Fondo} from "../../src/Fondo.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Destino del Fondo que, mientras lo llaman, intenta de todo contra los demás contratos y apunta lo que le sale.
contract DestinoLadron {
    Liquidador immutable LIQ;
    Moneda immutable MONEDA;
    Caja immutable CAJA;
    Boveda immutable BOVEDA;
    Fondo immutable FONDO;
    uint256 public aciertos;

    constructor(Liquidador l) {
        LIQ = l;
        MONEDA = l.MONEDA();
        CAJA = l.CAJA();
        BOVEDA = l.BOVEDA();
        FONDO = l.FONDO();
    }

    function golpe() external {
        address yo = address(this);
        uint256 v = MONEDA.balanceOf(address(FONDO));
        _probar(address(MONEDA), abi.encodeCall(MONEDA.transferFrom, (address(FONDO), yo, v)));
        _probar(address(MONEDA), abi.encodeCall(MONEDA.transferFrom, (address(FONDO), yo, 0)));
        _probar(address(MONEDA), abi.encodeCall(MONEDA.transferFrom, (address(CAJA), yo, 1)));
        _probar(address(MONEDA), abi.encodeCall(MONEDA.abrir, ()));
        _probar(address(MONEDA), abi.encodeCall(MONEDA.acunar, (1000, 1)));
        _probar(address(CAJA), abi.encodeCall(CAJA.abrirEpoca, (1000, "x", 0, 0)));
        _probar(address(LIQ), abi.encodeCall(LIQ.nombrar, (0, address(1), yo)));
        _probar(address(FONDO), abi.encodeCall(FONDO.schedule, (yo, 0, "", 0, "x", 7 * MONEDA.DIA())));
        _probar(address(FONDO), abi.encodeCall(FONDO.updateDelay, (0)));
        _probar(address(FONDO), abi.encodeCall(FONDO.grantRole, (FONDO.PROPOSER_ROLE(), yo)));
    }

    function _probar(address a, bytes memory d) private {
        (bool bien,) = a.call(d);
        if (bien) ++aciertos;
    }
}

/// @dev Silla de contrato que mira cómo están las demás y contesta según le convenga. No puede escribir nada.
contract SillaQueMira is IERC1271 {
    Liquidador public liq;

    function mirar(Liquidador l) external {
        liq = l;
    }

    function isValidSignature(bytes32, bytes memory) external view returns (bytes4) {
        (bool bien,) = address(liq).staticcall(abi.encodeCall(liq.finalizar, ()));
        (bool otra,) = address(liq).staticcall(abi.encodeCall(liq.presente, ()));
        return bien || otra ? bytes4(0) : IERC1271.isValidSignature.selector;
    }
}

/// @dev Ataques que no funcionaban ya antes de la revisión: quedan escritos para que se vea qué se probó.
contract ResistenTest is Base {
    address ana;
    address berto;
    address ladron;

    function setUp() public {
        _desplegar(86400, 0, 365);
        ana = _persona("ana");
        berto = _persona("berto");
        ladron = _persona("ladron");
    }

    /// El Fondo llama a un contrato ladrón, con la moneda abierta y con dinero dentro: no saca nada de ningún sitio.
    function test_un_destino_ladron_no_saca_nada() public {
        for (uint32 e; e < 3; ++e) {
            _pagarEpoca(e, 1e18, 0, _uno(ana, 17e18, 0));
        }
        vm.warp(moneda.apertura());
        DestinoLadron d = new DestinoLadron(liq);
        uint256[3] memory antes =
            [moneda.balanceOf(address(fondo)), moneda.balanceOf(address(caja)), moneda.balanceOf(address(boveda))];
        _porElFondo(address(d), abi.encodeCall(d.golpe, ()), "golpe");
        assertEq(d.aciertos(), 0);
        assertEq(moneda.balanceOf(address(d)), 0);
        assertEq(moneda.balanceOf(address(fondo)), antes[0]);
        assertEq(moneda.balanceOf(address(caja)), antes[1]);
        assertEq(moneda.balanceOf(address(boveda)), antes[2]);
    }

    /// Quien ejecuta da poco gas para que el pago falle por dentro y la acción quede como hecha: no queda hecha nunca.
    /// forge-config: default.fuzz.runs = 200
    function testFuzz_con_poco_gas_no_se_quema_una_accion(uint256 gas_) public {
        _pagarEpoca(0, 1e18, 0, _uno(ana, 17e18, 0));
        vm.warp(moneda.apertura());
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (berto, 1e18)), "pago");
        bytes32 id = _programar(a, SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        gas_ = bound(gas_, 21_000, 300_000);
        (bool bien,) = address(fondo).call{gas: gas_}(
            abi.encodeCall(fondo.execute, (a.destino, a.valor, a.datos, bytes32(0), a.sal))
        );
        assertEq(fondo.isOperationDone(id), bien);
        assertEq(moneda.balanceOf(berto), bien ? 1e18 : 0);
    }

    /// Lo mismo con un lote de cobros: o se paga y se apunta, o ninguna de las dos cosas.
    /// forge-config: default.fuzz.runs = 200
    function testFuzz_con_poco_gas_no_se_pierde_un_cobro(uint256 gas_) public {
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(0, _uno(ana, 17e18, 0));
        _madurar(0);
        _publicar(_informe(0, 1e18, 0, raiz), SEIS);
        _finalizar();
        gas_ = bound(gas_, 21_000, 200_000);
        (bool bien,) = address(caja).call{gas: gas_}(abi.encodeCall(caja.cobrar, (c)));
        assertEq(caja.cobrada(0, ana), bien);
        assertEq(moneda.balanceOf(ana), bien ? 17e18 : 0);
        assertEq(caja.comprometido(), bien ? 0 : 17e18);
    }

    /// Y al finalizar: con poco gas no queda la época a medias.
    /// forge-config: default.fuzz.runs = 200
    function testFuzz_con_poco_gas_no_se_finaliza_a_medias(uint256 gas_) public {
        _madurar(0);
        _publicar(_informe(0, 1e18, 0, "raiz"), SEIS);
        (,, uint40 fin) = liq.pendiente();
        vm.warp(fin);
        gas_ = bound(gas_, 21_000, 400_000);
        (bool bien,) = address(liq).call{gas: gas_}(abi.encodeCall(liq.finalizar, ()));
        assertEq(moneda.acunado(), bien ? 20e18 : 0);
        assertEq(caja.comprometido(), bien ? 17e18 : 0);
        (,, fin) = liq.pendiente();
        assertEq(fin == 0, bien);
    }

    /// Una silla de contrato que intenta entrar por la puerta de atrás mientras le preguntan la firma.
    function test_una_silla_que_mira_no_puede_tocar_nada() public {
        SillaQueMira s = new SillaQueMira();
        address[9] memory a = _nueve();
        a[4] = address(s);
        _usar(new Liquidador("X", "X", empresa, a, block.timestamp, DIA, 0, block.timestamp + 365 * DIA));
        s.mirar(liq);
        _madurar(0);
        Liquidador.Informe memory r = _informe(0, 1e18, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0x2f);
        f[4] = "x";
        liq.publicar(r, f);
        (,, uint40 fin) = liq.pendiente();
        assertGt(fin, 0);
    }

    /// Con la moneda cerrada, quien gana puede anular una firma que dio por error: gasta su número recargando cero.
    function test_cerrada_se_puede_anular_una_firma_propia() public {
        _pagarEpoca(0, 1e18, 0, _uno(ana, 17e18, 0));
        uint256 t = moneda.apertura();
        bytes memory f = _autorizacion(ana, ladron, 17e18, t, t + 100 * DIA, "n");
        bytes memory nada = _autorizacion(ana, address(caja), 0, 0, type(uint256).max, "n");
        moneda.transferWithAuthorization(ana, address(caja), 0, 0, type(uint256).max, "n", nada);
        vm.warp(t + 1);
        vm.expectRevert(Moneda.AutorizacionUsada.selector);
        moneda.transferWithAuthorization(ana, ladron, 17e18, t, t + 100 * DIA, "n", f);
    }

    /// Cinco llaves, todas las combinaciones: ni publican, ni confirman, ni mueven el Fondo.
    function test_ninguna_combinacion_de_cinco_llaves_publica_ni_programa() public {
        _madurar(0);
        Liquidador.Informe memory r = _informe(0, 1e18, 0, "raiz");
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.burn, (0)), "a");
        bytes[] memory p = _firmas(liq.resumenInforme(r), TODAS);
        bytes[] memory q = _firmas(liq.resumenAccion(a), TODAS);
        uint256 probadas;
        for (uint256 m; m <= TODAS; ++m) {
            uint256 n;
            bytes[] memory x = new bytes[](9);
            bytes[] memory y = new bytes[](9);
            for (uint256 i; i < 9; ++i) {
                if (m >> i & 1 == 0) continue;
                ++n;
                (x[i], y[i]) = (p[i], q[i]);
            }
            if (n != 5) continue;
            ++probadas;
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
            liq.publicar(r, x);
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
            liq.programar(a, y);
        }
        assertEq(probadas, 126);
    }

    /// Monedas enviadas a la Caja, la Bóveda o el Fondo entre publicar y finalizar no atascan ni desvían el pago.
    /// forge-config: default.fuzz.runs = 200
    function testFuzz_regalos_en_mal_momento_no_atascan(uint256 x, uint256 y, uint256 z) public {
        _pagarEpoca(0, 100e18, 0, _uno(ana, 1700e18, 0));
        vm.warp(moneda.apertura());
        uint32 e = 53;
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(e, _uno(berto, 17e18, 0));
        _madurar(e);
        _publicar(_informe(e, 1e18, 0, raiz), SEIS);
        x = bound(x, 0, 500e18);
        y = bound(y, 0, 500e18);
        z = bound(z, 0, 500e18);
        vm.startPrank(ana);
        moneda.transfer(address(caja), x);
        moneda.transfer(address(boveda), y);
        moneda.transfer(address(fondo), z);
        vm.stopPrank();
        _finalizar();
        caja.cobrar(c);
        assertEq(moneda.balanceOf(berto), 17e18);
        assertEq(caja.disponible(), x);
        assertEq(caja.comprometido(), 0);
        assertEq(boveda.liberable(), 200e18 * (block.timestamp >= GENESIS + 405 * DIA ? 1 : 0));
    }
}
