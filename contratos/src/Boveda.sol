// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {SafeCast} from "@openzeppelin/contracts/utils/math/SafeCast.sol";
import {Checkpoints} from "@openzeppelin/contracts/utils/structs/Checkpoints.sol";
import {IConMoneda, Moneda} from "./Moneda.sol";

/// @title Bóveda
/// @notice Guarda la parte de la empresa. Cada moneda sale 365 DIA después de crearse, y solo hacia la empresa. Si
/// alguien envía aquí monedas suyas, su plazo cuenta desde la siguiente vez que se llame a `anotar`.
/// No hay forma de adelantarlo ni de cambiar el destino. En un ensayo no sale nunca, porque la moneda no lo permite.
contract Boveda {
    using Checkpoints for Checkpoints.Trace208;

    address public immutable LIQUIDADOR;
    address public immutable EMPRESA;
    uint256 public immutable BLOQUEO;

    /// Monedas ya entregadas a la empresa.
    uint256 public liberado;
    /// Total recibido desde el principio, anotado con la hora en que se vio.
    Checkpoints.Trace208 private _recibido;

    event Liberado(uint256 cantidad);

    error NadaQueLiberar();

    constructor(address liquidador, address empresa, uint256 bloqueo) {
        LIQUIDADOR = liquidador;
        EMPRESA = empresa;
        BLOQUEO = bloqueo;
    }

    function _moneda() private view returns (Moneda) {
        return IConMoneda(LIQUIDADOR).MONEDA();
    }

    /// @notice Apunta lo que ha llegado desde la última vez. El Liquidador lo hace en cada pago; también puede
    /// hacerlo cualquiera, sin efecto si no hay nada nuevo.
    function anotar() external {
        uint256 total = _moneda().balanceOf(address(this)) + liberado;
        if (total > _recibido.latest()) {
            _recibido.push(SafeCast.toUint48(block.timestamp), SafeCast.toUint208(total));
        }
    }

    /// @notice Monedas que ya cumplieron su plazo y siguen aquí.
    function liberable() public view returns (uint256) {
        if (block.timestamp < BLOQUEO) return 0;
        return _recibido.upperLookupRecent(SafeCast.toUint48(block.timestamp - BLOQUEO)) - liberado;
    }

    /// @notice Entrega a la empresa lo que ya cumplió su plazo. Lo puede enviar cualquiera.
    function liberar() external {
        uint256 cantidad = liberable();
        if (cantidad == 0) revert NadaQueLiberar();
        liberado += cantidad;
        emit Liberado(cantidad);
        // La Moneda solo devuelve `true` o falla.
        // slither-disable-next-line unchecked-transfer
        _moneda().transfer(EMPRESA, cantidad);
    }
}
