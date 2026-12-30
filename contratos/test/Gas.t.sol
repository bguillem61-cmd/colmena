// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Registro} from "../src/Registro.sol";
import {Base} from "./Base.sol";

/// @dev Cuánto cuesta cada cosa, contada como una transacción entera (con sus 21.000 de base y sus datos).
/// Para verlo: forge test --match-contract GasTest -vv
/// forge-config: default.isolate = true
contract GasTest is Base {
    function setUp() public {
        _desplegar(86400, 0);
    }

    function _apuntar(string memory que, uint256 techo) private {
        uint256 gas = vm.lastFrameGas().gasTotalUsed;
        emit log_named_uint(que, gas);
        assertLt(gas, techo, que);
    }

    /// Las cuentas ya existen y tienen saldo, como en una semana cualquiera.
    function _gente(uint256 n) private returns (address[] memory a) {
        a = new address[](n);
        for (uint256 i; i < n; ++i) {
            a[i] = address(uint160(uint256(keccak256(abi.encode("cuenta", i)))));
        }
        _pagarEpoca(0, 1e20, 0, _iguales(a, 1e20));
    }

    function test_gas_desplegar() public {
        address[9] memory a = _nueve();
        uint256 gas = gasleft();
        new Liquidador("MONEDA DE PRUEBA", "PRUEBA", empresa, a, block.timestamp, DIA, 0, block.timestamp + 365 * DIA);
        gas -= gasleft();
        emit log_named_uint("desplegar los cinco", gas);
        assertLt(gas, 9_000_000);
        gas = gasleft();
        new Registro(address(fondo));
        gas -= gasleft();
        emit log_named_uint("desplegar el Registro", gas);
        assertLt(gas, 1_500_000);
    }

    function test_gas_informes() public {
        _gente(3);
        _madurar(1);
        Liquidador.Informe memory r = _informe(1, 1e20, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), SEIS);
        uint256 foto = vm.snapshotState();
        liq.publicar(r, f);
        _apuntar("publicar con 6 firmas", 420_000);
        vm.revertToState(foto);
        f = _firmas(liq.resumenInforme(r), TODAS);
        liq.publicar(r, f);
        _apuntar("publicar con 9 firmas", 470_000);
        foto = vm.snapshotState();
        f = _firmas(liq.resumenVeto(), TRES);
        liq.vetar(f);
        _apuntar("vetar con 3 firmas", 160_000);
        vm.revertToState(foto);
        vm.warp(block.timestamp + 3 * DIA);
        liq.finalizar();
        _apuntar("finalizar", 260_000);
    }

    function test_gas_cobrar() public {
        address[] memory a = _gente(1000);
        Pago[] memory p = _iguales(a, 1e20);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(1, p);
        _madurar(1);
        _publicar(_informe(1, 1e20, 0, raiz), SEIS);
        _finalizar();
        uint256[3] memory n = [uint256(1), 10, 50];
        uint256[3] memory techo = [uint256(130_000), 700_000, 3_200_000];
        for (uint256 k; k < 3; ++k) {
            Caja.Cobro[] memory x = new Caja.Cobro[](n[k]);
            for (uint256 i; i < n[k]; ++i) {
                x[i] = c[100 * (k + 1) + i];
            }
            caja.cobrar(x);
            _apuntar(string.concat("cobrar ", vm.toString(n[k]), " de 1000 hojas"), techo[k]);
        }
    }

    function test_gas_monedas() public {
        address ana = _persona("ana");
        _ganar(ana, 1e20);
        vm.prank(ana);
        moneda.transfer(cualquiera, 1);
        _apuntar("enviar", 60_000);
        uint256 b = block.timestamp + 900;
        bytes memory f = _autorizacion(ana, address(caja), 1e18, 0, b, "n");
        moneda.transferWithAuthorization(ana, address(caja), 1e18, 0, b, "n", f);
        _apuntar("recargar con firma", 120_000);
        vm.warp(block.timestamp + 365 * DIA);
        boveda.liberar();
        _apuntar("liberar", 120_000);
    }

    function test_gas_fondo_y_sillas() public {
        address ana = _persona("ana");
        _ganar(ana, 1e20);
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (ana, 1)), "s");
        bytes[] memory f = _firmas(liq.resumenAccion(a), SEIS);
        liq.programar(a, f);
        _apuntar("programar con 6 firmas", 450_000);
        vm.warp(block.timestamp + 7 * DIA);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        _apuntar("ejecutar un pago", 90_000);
        vm.warp(block.timestamp + 61 * DIA);
        vm.prank(ana);
        liq.aspirar(0);
        _apuntar("aspirar", 130_000);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        _apuntar("ocupar", 110_000);
        vm.prank(ana);
        liq.presente();
        _apuntar("presente", 40_000);
        vm.prank(cualquiera);
        liq.presente();
        _apuntar("aceptar un nombramiento", 70_000);
    }
}

/// @dev Lo que cuesta entregar las firmas de un relevo por mayoría, contado como una transacción entera.
/// forge-config: default.isolate = true
contract MayoriaGasTest is Base {
    // Lo más que admite una transacción en Arbitrum One.
    uint256 constant TOPE_GAS = 32_000_000;
    uint256 constant TOPE_BYTES = 95_000;

    /// Personas con llave, de menor a mayor dirección.
    function _gente(uint256 n) private returns (address[] memory a) {
        uint256[] memory x = new uint256[](n);
        for (uint256 i; i < n; ++i) {
            address quien = vm.addr(i + 1);
            claveDe[quien] = i + 1;
            x[i] = uint160(quien);
        }
        x = vm.sort(x);
        a = new address[](n);
        for (uint256 i; i < n; ++i) {
            a[i] = address(uint160(x[i]));
        }
    }

    /// Cuántas firmas caben en una transacción: manda el tamaño, no el gas. Ganan todas lo mismo: hace falta la mitad más una.
    function test_gas_entregar_un_relevo() public {
        _desplegar(86400, 0);
        uint256[5] memory n = [uint256(1), 490, 1000, 2000, 4000];
        address[] memory a = _gente(4000);
        _pagarEpoca(0, 4e21, 0, _iguales(a, 4e21));
        vm.warp(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r;
        r.caduca = uint40(block.timestamp + 60 * DIA);
        for (uint256 i; i < 9; ++i) {
            r.nuevos[i] = a[i];
        }
        bytes32 resumen = liq.resumenRelevo(r);
        uint256 foto = vm.snapshotState();
        for (uint256 k; k < 5; ++k) {
            address[] memory cuentas = new address[](n[k]);
            bytes[] memory f = new bytes[](n[k]);
            for (uint256 i; i < n[k]; ++i) {
                (cuentas[i], f[i]) = (a[i], _firma(a[i], resumen));
            }
            liq.relevar{gas: 200_000_000}(r, cuentas, f);
            uint256 gas = vm.lastFrameGas().gasTotalUsed;
            emit log_named_uint(string.concat("entregar ", vm.toString(n[k]), " firmas"), gas);
            uint256 largo = abi.encodeCall(liq.relevar, (r, cuentas, f)).length;
            emit log_named_uint("   bytes", largo);
            assertEq(gas < TOPE_GAS, n[k] <= 2000);
            assertEq(largo < TOPE_BYTES, n[k] <= 490);
            (address quien,,,) = liq.asiento(0);
            assertEq(quien == a[0], n[k] > 2000, "mas de la mitad");
            vm.revertToState(foto);
        }
    }
}
