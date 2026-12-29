// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {EIP712} from "@openzeppelin/contracts/utils/cryptography/EIP712.sol";
import {SignatureChecker} from "@openzeppelin/contracts/utils/cryptography/SignatureChecker.sol";

/// @notice Lo único que los demás contratos necesitan saber del Liquidador que los creó.
interface IConMoneda {
    function MONEDA() external view returns (Moneda);
    function EMPRESA() external view returns (address);
}

/// @title Moneda
/// @notice No se puede parar ni cambiar. Solo crea monedas el Liquidador, una vez por época y con tope.
/// Hasta la fecha `apertura` está cerrada: se gana, se guarda, se gasta en la Caja y se destruye, pero no pasa de una
/// persona a otra. La empresa puede adelantar esa fecha una vez, con 7 DIA de aviso. Nadie puede retrasarla ni volver a
/// cerrarla.
/// Si `FIN` no es 0 es una moneda de ensayo: no se abre nunca y deja de funcionar en esa fecha.
contract Moneda is ERC20, EIP712 {
    /// Tope de monedas creadas en toda la historia. Lo que se destruye no vuelve a crearse.
    uint256 public constant CAP = 1_000_000_000e18;

    bytes32 private constant TIPO_TRANSFERENCIA = keccak256(
        "TransferWithAuthorization(address from,address to,uint256 value,uint256 validAfter,uint256 validBefore,bytes32 nonce)"
    );

    address public immutable LIQUIDADOR;
    address public immutable CAJA;
    address public immutable BOVEDA;
    address public immutable FONDO;
    uint256 public immutable GENESIS;
    uint256 public immutable DIA;
    uint256 public immutable FIN;

    /// Desde cuándo se puede enviar entre personas. Solo baja. En un ensayo es 0 y no cuenta: ver `abiertaEn`.
    uint256 public apertura;
    /// Monedas creadas desde el principio, sin restar las destruidas. Nunca baja.
    uint256 public acunado;
    /// Primera época que todavía se puede pagar.
    uint32 public proximaEpoca;
    /// Lo creado justo antes de pagar cada época: con esto cualquiera rehace su presupuesto, aunque pasen años.
    /// En una época sin pagar es 0; la Caja dice cuáles están pagadas.
    mapping(uint32 epoca => uint256) public acunadoAntes;
    /// Total enviado a la Caja por cada cuenta. Nunca baja.
    mapping(address cuenta => uint256) public cargado;
    /// Números de autorización ya usados por cada cuenta.
    mapping(address cuenta => mapping(bytes32 numero => bool)) public authorizationState;

    event Acunado(uint32 indexed epoca, uint256 cantidad);
    event AuthorizationUsed(address indexed authorizer, bytes32 indexed nonce);
    event AperturaAnunciada(uint256 desde);

    error NoAutorizado();
    error EnsayoTerminado();
    error TodaviaCerrada();
    error NoSePuedeAbrir();
    error PermisoProhibido();
    error EpocaInvalida();
    error CantidadInvalida();
    error AutorizacionFueraDeHora();
    error AutorizacionUsada();
    error FirmaInvalida();

    constructor(
        string memory nombre,
        string memory simbolo,
        address liquidador,
        address caja,
        address boveda,
        address fondo,
        uint256 genesis,
        uint256 dia,
        uint256 fin,
        uint256 aperturaMaxima
    ) ERC20(nombre, simbolo) EIP712(nombre, "1") {
        LIQUIDADOR = liquidador;
        CAJA = caja;
        BOVEDA = boveda;
        FONDO = fondo;
        GENESIS = genesis;
        DIA = dia;
        FIN = fin;
        apertura = aperturaMaxima;
    }

    /// @notice Una época dura 7 DIA.
    function inicioDeEpoca(uint256 e) public view returns (uint256) {
        return GENESIS + e * 7 * DIA;
    }

    /// @notice Máximo que se puede crear por una época, en unidades de 20 wei: 1/3000 de lo que queda por crear en
    /// la época 0, subiendo poco a poco hasta 1/300 desde la época 52.
    function presupuesto(uint256 e) public view returns (uint256) {
        return (CAP - acunado) * (52 + 9 * (e < 52 ? e : 52)) / 3_120_000;
    }

    /// @notice Crea 20u wei: 17u para quien trabajó (Caja), 2u para la empresa (Bóveda) y 1u para el Fondo.
    function acunar(uint32 e, uint256 u) external {
        if (msg.sender != LIQUIDADOR) revert NoAutorizado();
        if (FIN != 0 && block.timestamp >= FIN) revert EnsayoTerminado();
        if (e < proximaEpoca || block.timestamp < inicioDeEpoca(uint256(e) + 1)) revert EpocaInvalida();
        if (u == 0 || u > presupuesto(e)) revert CantidadInvalida();
        proximaEpoca = e + 1;
        acunadoAntes[e] = acunado;
        acunado += 20 * u;
        _mint(CAJA, 17 * u);
        _mint(BOVEDA, 2 * u);
        _mint(FONDO, u);
        emit Acunado(e, 20 * u);
    }

    /// @notice Si en el momento `t` se puede enviar entre personas. Lo que diga de cualquier momento anterior a dentro de
    /// 7 DIA ya no cambia nunca.
    function abiertaEn(uint256 t) public view returns (bool) {
        return FIN == 0 && t >= apertura;
    }

    /// @notice Adelanta la apertura a dentro de 7 DIA. Solo la empresa, y una sola vez: repetirlo ya no adelanta nada.
    function abrir() external {
        if (msg.sender != IConMoneda(LIQUIDADOR).EMPRESA()) revert NoAutorizado();
        uint256 desde = block.timestamp + 7 * DIA;
        if (desde >= apertura) revert NoSePuedeAbrir();
        apertura = desde;
        emit AperturaAnunciada(desde);
    }

    /// @notice Destruye monedas propias.
    function burn(uint256 v) external {
        _burn(msg.sender, v);
    }

    /// @notice Envío firmado por el dueño y entregado por cualquiera, que paga la comisión (tipo ERC-3009).
    /// Vale solo entre `validAfter` y `validBefore`, sin incluirlos, y una sola vez por número.
    function transferWithAuthorization(
        address from,
        address to,
        uint256 value,
        uint256 validAfter,
        uint256 validBefore,
        bytes32 nonce,
        bytes calldata firma
    ) external {
        if (block.timestamp <= validAfter || block.timestamp >= validBefore) {
            revert AutorizacionFueraDeHora();
        }
        if (authorizationState[from][nonce]) revert AutorizacionUsada();
        bytes32 resumen = _hashTypedDataV4(
            keccak256(abi.encode(TIPO_TRANSFERENCIA, from, to, value, validAfter, validBefore, nonce))
        );
        if (!SignatureChecker.isValidSignatureNowCalldata(from, resumen, firma)) revert FirmaInvalida();
        authorizationState[from][nonce] = true;
        emit AuthorizationUsed(from, nonce);
        _transfer(from, to, value);
    }

    /// @dev Todo movimiento pasa por aquí: envíos, creación y destrucción.
    function _update(address de, address a, uint256 v) internal override {
        if (de != address(0) && a != address(0)) {
            if (FIN != 0 && block.timestamp >= FIN) revert EnsayoTerminado();
            if (de != CAJA && a != CAJA && !abiertaEn(block.timestamp)) revert TodaviaCerrada();
            if (a == CAJA) cargado[de] += v;
        }
        super._update(de, a, v);
    }

    /// @dev Cerrada, nadie puede dar permiso sobre sus monedas. El Fondo no puede nunca: un permiso dejaría sacar sus
    /// ingresos futuros sin el aviso de 7 DIA.
    function _approve(address dueno, address gastador, uint256 v, bool avisar) internal override {
        if (dueno == FONDO || !abiertaEn(block.timestamp)) revert PermisoProhibido();
        super._approve(dueno, gastador, v, avisar);
    }
}
