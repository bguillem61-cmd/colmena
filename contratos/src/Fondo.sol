// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {TimelockController} from "@openzeppelin/contracts/governance/TimelockController.sol";

/// @title Fondo
/// @notice Guarda el 5 % común. Todo lo que hace se anuncia con 7 DIA de antelación. Solo el Liquidador propone y
/// cancela; pasado el plazo, ejecuta cualquiera durante 28 DIA. Después la acción ya no vale.
/// No tiene administrador: nadie puede dar permisos ni cambiar el plazo.
contract Fondo is TimelockController {
    error PlazoFijo();
    error AccionCaducada();
    error SinLotes();

    constructor(address liquidador, uint256 plazo)
        TimelockController(plazo, _lista(liquidador), _lista(address(0)), address(0))
    {
        _revokeRole(DEFAULT_ADMIN_ROLE, address(this));
    }

    /// @notice Ejecuta una acción anunciada hace entre 7 y 35 DIA. Nada puede quedarse guardado para más adelante.
    function execute(address target, uint256 value, bytes calldata payload, bytes32 predecessor, bytes32 salt)
        public
        payable
        override
    {
        uint256 lista = getTimestamp(hashOperation(target, value, payload, predecessor, salt));
        if (lista > DONE_TIMESTAMP && block.timestamp > lista + 4 * getMinDelay()) revert AccionCaducada();
        super.execute(target, value, payload, predecessor, salt);
    }

    /// @notice Siempre falla: las acciones van de una en una, y así todas caducan igual.
    function executeBatch(address[] calldata, uint256[] calldata, bytes[] calldata, bytes32, bytes32)
        public
        payable
        override
    {
        revert SinLotes();
    }

    /// @notice Siempre falla: el plazo no cambia nunca.
    function updateDelay(uint256) public pure override {
        revert PlazoFijo();
    }

    function _lista(address quien) private pure returns (address[] memory l) {
        l = new address[](1);
        l[0] = quien;
    }
}
