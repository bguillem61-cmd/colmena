// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {stdError} from "forge-std/StdError.sol";
import {IERC20Errors} from "@openzeppelin/contracts/interfaces/draft-IERC6093.sol";
import {IERC1271} from "@openzeppelin/contracts/interfaces/IERC1271.sol";
import {ECDSA} from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Base} from "./Base.sol";

/// @dev Cartera de contrato que acepta la firma de su dueño.
contract CarteraDeContrato is IERC1271 {
    address immutable DUENO;

    constructor(address dueno) {
        DUENO = dueno;
    }

    function isValidSignature(bytes32 h, bytes memory f) external view returns (bytes4) {
        (address quien,,) = ECDSA.tryRecover(h, f);
        return quien == DUENO ? IERC1271.isValidSignature.selector : bytes4(0);
    }

    function llamar(address a, bytes calldata d) external returns (bytes memory) {
        require(msg.sender == DUENO);
        (bool bien, bytes memory r) = a.call(d);
        require(bien, "fallo");
        return r;
    }
}

contract MonedaTest is Base {
    address ana;
    address berto;

    function setUp() public {
        _desplegar(86400, 0);
        ana = _persona("ana");
        berto = _persona("berto");
    }

    // ------------------------------------------------------------ nacimiento

    function test_nace_vacia_y_enlazada() public view {
        assertEq(moneda.totalSupply(), 0);
        assertEq(moneda.acunado(), 0);
        assertEq(moneda.proximaEpoca(), 0);
        assertEq(moneda.CAP(), 1_000_000_000e18);
        assertEq(moneda.decimals(), 18);
        assertEq(moneda.LIQUIDADOR(), address(liq));
        assertEq(moneda.CAJA(), address(caja));
        assertEq(moneda.BOVEDA(), address(boveda));
        assertEq(moneda.FONDO(), address(fondo));
        assertEq(moneda.GENESIS(), GENESIS);
        assertEq(moneda.DIA(), 86400);
        assertEq(moneda.FIN(), 0);
        assertEq(moneda.name(), "MONEDA DE PRUEBA");
        assertEq(moneda.symbol(), "PRUEBA");
        assertEq(moneda.inicioDeEpoca(0), GENESIS);
        assertEq(moneda.inicioDeEpoca(3), GENESIS + 21 * 86400);
        (, string memory nombre, string memory version, uint256 cadena, address contrato,,) = moneda.eip712Domain();
        assertEq(nombre, "MONEDA DE PRUEBA");
        assertEq(version, "1");
        assertEq(cadena, 42161);
        assertEq(contrato, address(moneda));
    }

    // ------------------------------------------------------------ presupuesto

    /// Valores calculados fuera, a mano, con la fórmula de la especificación.
    function test_presupuesto_valores_de_la_rampa() public view {
        assertEq(moneda.presupuesto(0), 16666666666666666666666);
        assertEq(moneda.presupuesto(1), 19551282051282051282051);
        assertEq(moneda.presupuesto(51), 163782051282051282051282);
        assertEq(moneda.presupuesto(52), 166666666666666666666666);
        assertEq(moneda.presupuesto(53), 166666666666666666666666);
        assertEq(moneda.presupuesto(1000), 166666666666666666666666);
        assertEq(moneda.presupuesto(type(uint256).max), 166666666666666666666666);
        // La semana 0 crea como mucho 1/3000 de lo que falta; desde la 52, 1/300.
        assertEq(20 * moneda.presupuesto(0) / 1e18, 333_333);
        assertEq(20 * moneda.presupuesto(52) / 1e18, 3_333_333);
    }

    /// Lo creado en la época 0 baja el presupuesto de la 1 (valor de referencia calculado aparte).
    function test_presupuesto_cuenta_lo_creado() public {
        uint256 u = moneda.presupuesto(0);
        _ganar(ana, u);
        assertEq(moneda.presupuesto(1), 19544764957264957264957);
    }

    /// Destruir monedas no deja crear más: el tope cuenta lo creado, no lo que queda.
    function test_destruir_no_devuelve_presupuesto() public {
        uint256 u = moneda.presupuesto(0);
        uint256 v = _ganar(ana, u);
        uint256 antes = moneda.presupuesto(1);
        vm.prank(ana);
        moneda.burn(v);
        assertEq(moneda.presupuesto(1), antes);
        assertEq(moneda.acunado(), 20 * u);
        assertEq(moneda.totalSupply(), 3 * u);
    }

    function testFuzz_presupuesto(uint256 creado, uint256 e) public {
        creado = bound(creado, 0, 1e27);
        vm.store(address(moneda), _huecoDeAcunado(), bytes32(creado));
        assertEq(moneda.acunado(), creado);
        uint256 semana = e < 52 ? e : 52;
        uint256 b = moneda.presupuesto(e);
        assertEq(b, (1e27 - creado) * (52 + 9 * semana) / 3_120_000);
        assertLe(creado + 20 * b, 1e27, "nunca puede pasar del tope");
        assertLe(b * 6000, 1e27 - creado, "nunca mas de 1/300 de lo que queda");
        if (e < 1e9) assertLe(b, moneda.presupuesto(e + 1), "la rampa no baja");
    }

    function _huecoDeAcunado() private returns (bytes32) {
        vm.record();
        moneda.acunado();
        (bytes32[] memory leidos,) = vm.accesses(address(moneda));
        assertEq(leidos.length, 1);
        return leidos[0];
    }

    // ------------------------------------------------------------ acuñar

    function test_acunar_limite_justo_y_uno_mas() public {
        vm.warp(moneda.inicioDeEpoca(1));
        uint256 u = moneda.presupuesto(0);
        vm.startPrank(address(liq));
        vm.expectRevert(Moneda.CantidadInvalida.selector);
        moneda.acunar(0, u + 1);
        vm.expectRevert(Moneda.CantidadInvalida.selector);
        moneda.acunar(0, 0);
        vm.expectRevert(Moneda.CantidadInvalida.selector);
        moneda.acunar(0, type(uint256).max);
        moneda.acunar(0, u);
        assertEq(moneda.balanceOf(address(caja)), 17 * u);
        assertEq(moneda.balanceOf(address(boveda)), 2 * u);
        assertEq(moneda.balanceOf(address(fondo)), u);
        assertEq(moneda.totalSupply(), 20 * u);
        assertEq(moneda.acunado(), 20 * u);
        assertEq(moneda.proximaEpoca(), 1);
    }

    function test_acunar_avisa_en_wei() public {
        vm.warp(moneda.inicioDeEpoca(1));
        vm.expectEmit(address(moneda));
        emit Moneda.Acunado(0, 20e18);
        vm.prank(address(liq));
        moneda.acunar(0, 1e18);
    }

    /// Dos años y medio de pagos al azar, con semanas saltadas. Al final, solo con lecturas, se rehace el presupuesto que
    /// tenía cada época cuando se pagó.
    /// forge-config: default.fuzz.runs = 200
    function testFuzz_el_presupuesto_de_cada_epoca_se_puede_rehacer(uint256 azar) public {
        uint256[130] memory visto;
        for (uint32 e; e < 130; ++e) {
            azar = uint256(keccak256(abi.encode(azar)));
            if (azar % 7 == 0) continue; // semana sin trabajo
            vm.warp(moneda.inicioDeEpoca(uint256(e) + 1) + azar % (90 * DIA));
            visto[e] = moneda.presupuesto(e);
            uint256 u = azar % 3 == 0 ? visto[e] : 1 + (azar >> 8) % visto[e];
            vm.prank(address(liq));
            moneda.acunar(e, u);
        }
        for (uint32 e; e < 130; ++e) {
            uint256 antes = moneda.acunadoAntes(e);
            if (visto[e] == 0) {
                assertEq(antes, 0, "epoca saltada");
                continue;
            }
            assertEq((moneda.CAP() - antes) * (52 + 9 * uint256(e < 52 ? e : 52)) / 3_120_000, visto[e]);
        }
    }

    function test_acunar_solo_epocas_terminadas_y_en_orden() public {
        vm.startPrank(address(liq));
        vm.warp(moneda.inicioDeEpoca(1) - 1);
        vm.expectRevert(Moneda.EpocaInvalida.selector);
        moneda.acunar(0, 1);
        vm.warp(moneda.inicioDeEpoca(1));
        moneda.acunar(0, 1);
        vm.expectRevert(Moneda.EpocaInvalida.selector);
        moneda.acunar(0, 1); // la misma época dos veces
        vm.expectRevert(Moneda.EpocaInvalida.selector);
        moneda.acunar(1, 1); // todavía no ha terminado
        vm.warp(moneda.inicioDeEpoca(10));
        moneda.acunar(5, 1); // se pueden saltar épocas sin trabajo
        assertEq(moneda.proximaEpoca(), 6);
        vm.expectRevert(Moneda.EpocaInvalida.selector);
        moneda.acunar(4, 1); // pero no volver atrás
        moneda.acunar(6, 1);
    }

    function test_acunar_ultima_epoca_posible_no_da_la_vuelta() public {
        vm.warp(moneda.inicioDeEpoca(uint256(type(uint32).max) + 1));
        vm.prank(address(liq));
        vm.expectRevert(stdError.arithmeticError);
        moneda.acunar(type(uint32).max, 1);
        assertEq(moneda.proximaEpoca(), 0);
    }

    function testFuzz_reparto_exacto_85_10_5(uint256 u, uint32 e) public {
        e = uint32(bound(e, 0, 5000));
        u = bound(u, 1, moneda.presupuesto(e));
        vm.warp(moneda.inicioDeEpoca(uint256(e) + 1));
        vm.prank(address(liq));
        moneda.acunar(e, u);
        uint256 total = moneda.totalSupply();
        assertEq(moneda.balanceOf(address(caja)) * 100, total * 85);
        assertEq(moneda.balanceOf(address(boveda)) * 100, total * 10);
        assertEq(moneda.balanceOf(address(fondo)) * 100, total * 5);
        assertEq(moneda.cargado(address(0)), 0, "crear no es recargar");
    }

    /// Mil años de presupuesto entero, semana a semana: nunca se llega al tope.
    function test_nunca_pasa_del_tope_aunque_se_cree_siempre_el_maximo() public {
        vm.startPrank(address(liq));
        for (uint32 e; e < 6000; ++e) {
            vm.warp(moneda.inicioDeEpoca(uint256(e) + 1));
            uint256 u = moneda.presupuesto(e);
            if (u == 0) break;
            moneda.acunar(e, u);
            if (e == 51) assertApproxEqRel(moneda.acunado(), 0.09e27, 0.01e18, unicode"9 % tras un año");
            if (e == 259) assertApproxEqRel(moneda.acunado(), 0.547e27, 0.01e18, unicode"54,7 % tras cinco años");
        }
        assertLt(moneda.acunado(), moneda.CAP());
        assertGt(moneda.acunado(), 0.99e27);
        assertEq(moneda.totalSupply(), moneda.acunado());
    }

    // ------------------------------------------------------------ moneda normal

    function test_normal_se_envia_desde_que_nace() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(berto, 1e18);
        assertEq(moneda.balanceOf(berto), 1e18);
        vm.prank(ana);
        moneda.approve(cualquiera, 2e18);
        vm.prank(cualquiera);
        moneda.transferFrom(ana, berto, 2e18);
        assertEq(moneda.balanceOf(berto), 3e18);
        assertEq(moneda.balanceOf(ana), v - 3e18);
        vm.prank(cualquiera);
        vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InsufficientAllowance.selector, cualquiera, 0, 1));
        moneda.transferFrom(ana, berto, 1);
    }

    function test_recargar_apunta_a_quien_paga() public {
        _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), 3e18);
        assertEq(moneda.cargado(ana), 3e18);
        assertEq(caja.disponible(), 3e18);
        vm.prank(ana);
        moneda.approve(cualquiera, 1e18);
        vm.prank(cualquiera);
        moneda.transferFrom(ana, address(caja), 1e18);
        assertEq(moneda.cargado(ana), 4e18, "cuenta para el dueno de las monedas");
        assertEq(moneda.cargado(cualquiera), 0);
        vm.prank(ana);
        moneda.transfer(berto, 1e18);
        assertEq(moneda.cargado(ana), 4e18, "enviar a otra persona no es recargar");
    }

    function test_destruir_solo_lo_propio() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(berto);
        vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InsufficientBalance.selector, berto, 0, 1));
        moneda.burn(1);
        vm.prank(ana);
        vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InsufficientBalance.selector, ana, v, v + 1));
        moneda.burn(v + 1);
        vm.prank(ana);
        moneda.burn(v);
        assertEq(moneda.balanceOf(ana), 0);
    }

    // ------------------------------------------------------------ envío con firma

    function test_firma_envia_y_paga_otro_la_comision() public {
        _ganar(ana, 1e18);
        uint256 ahora = block.timestamp;
        bytes memory f = _autorizacion(ana, berto, 5e18, ahora - 1, ahora + 900, "n1");
        vm.expectEmit(address(moneda));
        emit Moneda.AuthorizationUsed(ana, "n1");
        vm.prank(cualquiera);
        moneda.transferWithAuthorization(ana, berto, 5e18, ahora - 1, ahora + 900, "n1", f);
        assertEq(moneda.balanceOf(berto), 5e18);
        assertTrue(moneda.authorizationState(ana, "n1"));
        assertFalse(moneda.authorizationState(berto, "n1"), "los numeros son de cada cuenta");
        assertFalse(moneda.authorizationState(ana, "n2"));
    }

    function test_firma_no_se_repite() public {
        _ganar(ana, 1e18);
        uint256 ahora = block.timestamp;
        bytes memory f = _autorizacion(ana, berto, 1e18, 0, ahora + 900, "n");
        moneda.transferWithAuthorization(ana, berto, 1e18, 0, ahora + 900, "n", f);
        vm.expectRevert(Moneda.AutorizacionUsada.selector);
        moneda.transferWithAuthorization(ana, berto, 1e18, 0, ahora + 900, "n", f);
        // Ni con otra firma buena que use el mismo número.
        f = _autorizacion(ana, cualquiera, 2e18, 0, ahora + 900, "n");
        vm.expectRevert(Moneda.AutorizacionUsada.selector);
        moneda.transferWithAuthorization(ana, cualquiera, 2e18, 0, ahora + 900, "n", f);
    }

    function test_firma_horario() public {
        _ganar(ana, 1e18);
        uint256 a = block.timestamp + 100;
        uint256 b = a + 900;
        bytes memory f = _autorizacion(ana, berto, 1, a, b, "n");
        vm.warp(a);
        vm.expectRevert(Moneda.AutorizacionFueraDeHora.selector);
        moneda.transferWithAuthorization(ana, berto, 1, a, b, "n", f);
        vm.warp(b);
        vm.expectRevert(Moneda.AutorizacionFueraDeHora.selector);
        moneda.transferWithAuthorization(ana, berto, 1, a, b, "n", f);
        uint256 foto = vm.snapshotState();
        vm.warp(a + 1);
        moneda.transferWithAuthorization(ana, berto, 1, a, b, "n", f);
        vm.revertToState(foto);
        vm.warp(b - 1);
        moneda.transferWithAuthorization(ana, berto, 1, a, b, "n", f);
    }

    /// Cambiar cualquier dato firmado, la cadena, el contrato o la forma de la firma la invalida.
    function test_firma_atada_a_todo() public {
        _ganar(ana, 1e18);
        uint256 b = block.timestamp + 900;
        bytes memory f = _autorizacion(ana, berto, 10, 0, b, "n");
        bytes4 mala = Moneda.FirmaInvalida.selector;
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(berto, ana, 10, 0, b, "n", f);
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, cualquiera, 10, 0, b, "n", f);
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 11, 0, b, "n", f);
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 10, 1, b, "n", f);
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 10, 0, b + 1, "n", f);
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 10, 0, b, "m", f);
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 10, 0, b, "n", "");
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 10, 0, b, "n", new bytes(65));

        vm.chainId(1);
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 10, 0, b, "n", f);
        vm.chainId(42161);

        // La misma firma no vale en otra moneda con el mismo nombre.
        Moneda primera = moneda;
        _desplegarOtra();
        vm.expectRevert(mala);
        moneda.transferWithAuthorization(ana, berto, 10, 0, b, "n", f);

        primera.transferWithAuthorization(ana, berto, 10, 0, b, "n", f);
    }

    function _desplegarOtra() private {
        address[9] memory a = _nueve();
        _usar(new Liquidador("MONEDA DE PRUEBA", "PRUEBA", empresa, a, block.timestamp, 86400, 0, 0));
    }

    /// Ni la gemela matemática de una firma (s alta), ni la forma corta de 64 bytes.
    function test_firma_no_maleable() public {
        _ganar(ana, 1e18);
        uint256 b = block.timestamp + 900;
        bytes32 resumen = _resumenTransferencia(moneda, ana, berto, 1, 0, b, "n");
        (uint8 v, bytes32 r, bytes32 s) = vm.sign(claveDe[ana], resumen);
        uint256 n = 0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141;
        bytes memory gemela = abi.encodePacked(r, bytes32(n - uint256(s)), v == 27 ? uint8(28) : uint8(27));
        vm.expectRevert(Moneda.FirmaInvalida.selector);
        moneda.transferWithAuthorization(ana, berto, 1, 0, b, "n", gemela);
        bytes memory corta = abi.encodePacked(r, bytes32(uint256(s) | (uint256(v - 27) << 255)));
        vm.expectRevert(Moneda.FirmaInvalida.selector);
        moneda.transferWithAuthorization(ana, berto, 1, 0, b, "n", corta);
    }

    function test_firma_sin_saldo_no_gasta_el_numero() public {
        uint256 b = block.timestamp + 900;
        bytes memory f = _autorizacion(ana, berto, 1, 0, b, "n");
        vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InsufficientBalance.selector, ana, 0, 1));
        moneda.transferWithAuthorization(ana, berto, 1, 0, b, "n", f);
        assertFalse(moneda.authorizationState(ana, "n"));
        f = _autorizacion(ana, address(0), 1, 0, b, "z");
        vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InvalidReceiver.selector, address(0)));
        moneda.transferWithAuthorization(ana, address(0), 1, 0, b, "z", f);
    }

    /// Nadie puede hacer pasar una firma por la de la dirección nula ni por la de los propios contratos.
    function test_firma_de_cuentas_sin_clave() public {
        _ganar(ana, 1e18);
        uint256 b = block.timestamp + 900;
        address[6] memory cuentas =
            [address(0), address(caja), address(boveda), address(fondo), address(liq), address(moneda)];
        for (uint256 i; i < cuentas.length; ++i) {
            vm.expectRevert(Moneda.FirmaInvalida.selector);
            moneda.transferWithAuthorization(cuentas[i], berto, 0, 0, b, "n", new bytes(65));
            bytes32 resumen = _resumenTransferencia(moneda, cuentas[i], berto, 1, 0, b, "n");
            bytes memory f = _firma(ana, resumen);
            vm.expectRevert(Moneda.FirmaInvalida.selector);
            moneda.transferWithAuthorization(cuentas[i], berto, 1, 0, b, "n", f);
        }
    }

    function test_firma_de_una_cartera_de_contrato() public {
        CarteraDeContrato c = new CarteraDeContrato(ana);
        _ganar(address(c), 1e18);
        uint256 b = block.timestamp + 900;
        bytes32 resumen = _resumenTransferencia(moneda, address(c), berto, 7, 0, b, "n");
        bytes memory ajena = _firma(berto, resumen);
        vm.expectRevert(Moneda.FirmaInvalida.selector);
        moneda.transferWithAuthorization(address(c), berto, 7, 0, b, "n", ajena);
        moneda.transferWithAuthorization(address(c), berto, 7, 0, b, "n", _firma(ana, resumen));
        assertEq(moneda.balanceOf(berto), 7);
    }

    /// LÍMITE CONOCIDO. Una cuenta normal que ha delegado en un programa (EIP-7702) tiene código, y la Moneda le pregunta a él
    /// si la firma vale. Si no sabe contestar, no vale hasta que quite la delegación. Cobrar y enviar ella misma sí puede.
    function test_limite_cuenta_con_codigo_delegado() public {
        vm.etch(ana, abi.encodePacked(hex"ef0100", address(caja))); // la Caja no sabe comprobar firmas
        _ganar(ana, 1e18);
        uint256 b = block.timestamp + 900;
        bytes memory f = _autorizacion(ana, berto, 1, 0, b, "n");
        vm.expectRevert(Moneda.FirmaInvalida.selector);
        moneda.transferWithAuthorization(ana, berto, 1, 0, b, "n", f);
        vm.prank(ana);
        moneda.transfer(berto, 1);
        vm.etch(ana, "");
        moneda.transferWithAuthorization(ana, berto, 1, 0, b, "n", f);
        assertEq(moneda.balanceOf(berto), 2);
    }

    function testFuzz_firma_de_otro_nunca_vale(uint256 clave, uint256 v, bytes32 numero) public {
        _ganar(ana, 1e18);
        clave = bound(clave, 1, type(uint128).max);
        vm.assume(vm.addr(clave) != ana);
        uint256 b = block.timestamp + 900;
        (uint8 vv, bytes32 r, bytes32 s) = vm.sign(clave, _resumenTransferencia(moneda, ana, berto, v, 0, b, numero));
        vm.expectRevert(Moneda.FirmaInvalida.selector);
        moneda.transferWithAuthorization(ana, berto, v, 0, b, numero, abi.encodePacked(r, s, vv));
    }

    /// No existe `permit`: nadie puede pedir una firma que dé permisos.
    function test_sin_permit() public {
        (bool bien,) = address(moneda)
            .call(
                abi.encodeWithSignature(
                    "permit(address,address,uint256,uint256,uint8,bytes32,bytes32)", ana, berto, 1, 1, 0, 0, 0
                )
            );
        assertFalse(bien);
    }
}
