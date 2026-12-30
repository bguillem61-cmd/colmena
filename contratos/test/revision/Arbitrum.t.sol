// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {ECDSA} from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Código al que una persona puede delegar su cuenta (EIP-7702). Solo agrupa llamadas: no sabe comprobar firmas.
contract DelegadoSinFirmas {
    function varias(address[] calldata a, bytes[] calldata d) external {
        require(msg.sender == address(this));
        for (uint256 i; i < a.length; ++i) {
            (bool bien,) = a[i].call(d[i]);
            require(bien);
        }
    }

    receive() external payable {}
}

/// @dev El mismo, pero sabe comprobar la firma de su dueño (ERC-1271).
contract DelegadoConFirmas {
    function isValidSignature(bytes32 h, bytes calldata f) external view returns (bytes4) {
        return ECDSA.recoverCalldata(h, f) == address(this) ? bytes4(0x1626ba7e) : bytes4(0);
    }
}

/// @dev Lo que cuesta en Arbitrum. Gas de una transacción entera, sin la parte que cobra Ethereum por los datos.
/// forge-config: default.isolate = true
contract ArbitrumGasTest is Base {
    function setUp() public {
        _desplegar(86400, 0, 365);
    }

    /// Una hoja de un árbol de 2^hondo cuentas: el resto del árbol son resúmenes cualesquiera.
    function _hojaHonda(uint32 e, address cuenta, uint256 nuevas, uint256 hondo)
        private
        pure
        returns (Caja.Cobro memory c, bytes32 raiz)
    {
        bytes32[] memory prueba = new bytes32[](hondo);
        raiz = keccak256(bytes.concat(keccak256(abi.encode(e, cuenta, nuevas, uint256(0)))));
        for (uint256 i; i < hondo; ++i) {
            prueba[i] = keccak256(abi.encode("hermano", e, i));
            raiz = raiz < prueba[i]
                ? keccak256(abi.encodePacked(raiz, prueba[i]))
                : keccak256(abi.encodePacked(prueba[i], raiz));
        }
        c = Caja.Cobro(e, cuenta, nuevas, 0, prueba);
    }

    /// 16 millones de cuentas (24 pisos). Una persona cobra una semana, y luego un año entero en un solo envío.
    function test_gas_y_tamano_de_un_ano_de_una_persona_entre_16_millones() public {
        address ana = makeAddr("ana");
        Caja.Cobro[] memory c = new Caja.Cobro[](53);
        for (uint32 e; e < 53; ++e) {
            bytes32 raiz;
            (c[e], raiz) = _hojaHonda(e, ana, 1e15, 24);
            _madurar(e);
            _publicar(_informe(e, 1e18, 0, raiz), SEIS);
            _finalizar();
        }
        Caja.Cobro[] memory una = new Caja.Cobro[](1);
        una[0] = c[0];
        Caja.Cobro[] memory ano = new Caja.Cobro[](52);
        for (uint256 i; i < 52; ++i) {
            ano[i] = c[i + 1];
        }
        caja.cobrar(una);
        uint256 g1 = vm.lastFrameGas().gasTotalUsed;
        caja.cobrar(ano);
        uint256 g52 = vm.lastFrameGas().gasTotalUsed;
        uint256 bytes52 = abi.encodeCall(caja.cobrar, (ano)).length;
        emit log_named_uint("gas, una semana", g1);
        emit log_named_uint("bytes, una semana", abi.encodeCall(caja.cobrar, (una)).length);
        emit log_named_uint("gas, 52 semanas juntas", g52);
        emit log_named_uint("gas por semana, juntas", g52 / 52);
        emit log_named_uint("bytes, 52 semanas juntas", bytes52);
        emit log_named_decimal_uint("ETH por persona y ano a 0,01 gwei", g52 * 0.01 gwei, 18);
        emit log_named_decimal_uint("ETH por persona y ano a 1 gwei", g52 * 1 gwei, 18);
        emit log_named_decimal_uint(
            "ETH por semana para 10 millones a 0,01 gwei", g52 / 52 * 10_000_000 * 0.01 gwei, 18
        );
        assertLt(bytes52, 95_000, "cabe en un envio de Arbitrum (95.000 bytes)");
        assertLt(g52, 16_777_216, "cabe en el limite por envio que ya usa Ethereum (2^24)");
    }

    /// Lo que paga la red cada semana no depende de cuánta gente haya: publicar y finalizar cuestan siempre lo mismo.
    function test_el_coste_fijo_de_la_red_no_crece_con_la_gente() public {
        uint256[2] memory gas;
        for (uint32 e; e < 3; ++e) {
            // la primera estrena huecos de memoria y no cuenta
            (, bytes32 raiz) = _hojaHonda(e, makeAddr("ana"), 1e15, e == 1 ? 2 : 32);
            _madurar(e);
            Liquidador.Informe memory r = _informe(e, 1e18, 0, raiz);
            bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
            liq.publicar(r, f);
            uint256 g = vm.lastFrameGas().gasTotalUsed;
            vm.warp(block.timestamp + 3 * DIA);
            liq.finalizar();
            g += vm.lastFrameGas().gasTotalUsed;
            if (e != 0) gas[e - 1] = g;
        }
        emit log_named_uint("con 4 cuentas", gas[0]);
        emit log_named_uint("con 4.000 millones", gas[1]);
        assertApproxEqRel(gas[0], gas[1], 0.02e18);
        emit log_named_decimal_uint("ETH por ano a 0,01 gwei", gas[1] * 52 * 0.01 gwei, 18);
        emit log_named_decimal_uint("ETH por ano a 10 gwei", gas[1] * 52 * 10 gwei, 18);
    }
}

/// @dev Firmas: cuentas normales que un día se convierten en «cuentas inteligentes».
contract ArbitrumFirmasTest is Base {
    address ana;

    function setUp() public {
        vm.setEvmVersion("prague"); // la primera versión con EIP-7702; Arbitrum One ya la tiene
        _desplegar(86400, 0, 0);
        ana = _persona("ana");
        _ganar(ana, 1e20);
    }

    /// LÍMITE. Si una persona convierte su cuenta en «inteligente» con un código que no sabe comprobar firmas, su firma
    /// de siempre deja de valer: ni recargas sin comisión, ni firma de silla. Lo arregla quitando la delegación.
    function test_limite_una_cuenta_delegada_pierde_su_firma_de_siempre() public {
        uint256 b = block.timestamp + 900;
        bytes memory f = _autorizacion(ana, address(caja), 1e18, 0, b, "n");
        uint256 foto = vm.snapshotState();
        moneda.transferWithAuthorization(ana, address(caja), 1e18, 0, b, "n", f); // hoy vale
        vm.revertToState(foto);

        DelegadoSinFirmas malo = new DelegadoSinFirmas();
        vm.signAndAttachDelegation(address(malo), claveDe[ana]);
        _unEnvio(); // cualquier envío lleva la delegación
        assertEq(ana.code.length, 23, "ef0100 y la direccion del codigo");
        vm.expectRevert(Moneda.FirmaInvalida.selector);
        moneda.transferWithAuthorization(ana, address(caja), 1e18, 0, b, "n", f);
        vm.prank(ana); // pagando ella la comisión sí puede
        moneda.transfer(address(caja), 1e18);

        DelegadoConFirmas bueno = new DelegadoConFirmas();
        vm.signAndAttachDelegation(address(bueno), claveDe[ana]);
        _unEnvio();
        moneda.transferWithAuthorization(ana, address(caja), 1e18, 0, b, "n", f); // con un código que sabe, vale
    }

    /// Lo mismo en una silla: con cuatro sillas delegadas así quedan cinco firmas y la red se para, sin haber perdido llaves.
    function test_limite_cuatro_sillas_delegadas_paran_la_red() public {
        _madurar(1);
        Liquidador.Informe memory r = _informe(1, 1e18, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
        DelegadoSinFirmas malo = new DelegadoSinFirmas();
        for (uint256 i; i < 4; ++i) {
            vm.signAndAttachDelegation(address(malo), claveDe[_titular(i)]);
            _unEnvio();
        }
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.publicar(r, f);
        for (uint256 i; i < 4; ++i) {
            f[i] = "";
        }
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
        liq.publicar(r, f);
    }

    /// Si un día hacen falta firmas de otra clase, una silla o una persona puede ser un contrato: no hay que tocar nada.
    /// Aquí la «firma nueva» es una palabra secreta, solo para enseñar que el contrato acepta lo que diga la cartera.
    function test_una_silla_y_una_persona_con_otra_clase_de_firma() public {
        CarteraDeOtraFirma w = new CarteraDeOtraFirma(keccak256("palabra"));
        _ganarPara(address(w));
        address[9] memory a = _nueve();
        a[0] = address(w);
        vm.prank(cualquiera);
        moneda.transferWithAuthorization(address(w), address(caja), 5, 0, block.timestamp + 1, "n", "palabra");
        assertEq(moneda.cargado(address(w)), 5);
        _usar(new Liquidador("X", "X", empresa, a, block.timestamp, DIA, 0, 0));
        GENESIS = block.timestamp;
        _madurar(0);
        Liquidador.Informe memory r = _informe(0, 1, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0x3e);
        f[0] = "palabra";
        liq.publicar(r, f);
    }

    function _unEnvio() private {
        (bool bien,) = cualquiera.call("");
        assertTrue(bien);
    }

    function _ganarPara(address w) private {
        _pagarEpoca(1, 1e18, 0, _uno(w, 17e18, 0));
    }

    /// Si la red cambia de número (una copia o una mudanza), las firmas de la otra no valen, y las nuevas sí.
    function test_si_cambia_el_numero_de_la_red_las_firmas_viejas_no_valen() public {
        uint256 b = block.timestamp + 900;
        bytes memory f = _autorizacion(ana, address(caja), 1e18, 0, b, "n");
        vm.chainId(999);
        vm.expectRevert(Moneda.FirmaInvalida.selector);
        moneda.transferWithAuthorization(ana, address(caja), 1e18, 0, b, "n", f);
        f = _autorizacion(ana, address(caja), 1e18, 0, b, "n");
        moneda.transferWithAuthorization(ana, address(caja), 1e18, 0, b, "n", f);
    }
}

contract CarteraDeOtraFirma {
    bytes32 immutable CLAVE;

    constructor(bytes32 c) {
        CLAVE = c;
    }

    function isValidSignature(bytes32, bytes calldata f) external view returns (bytes4) {
        return keccak256(f) == CLAVE ? bytes4(0x1626ba7e) : bytes4(0);
    }
}
