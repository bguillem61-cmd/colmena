// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {MerkleProof} from "@openzeppelin/contracts/utils/cryptography/MerkleProof.sol";
import {IConMoneda, Moneda} from "./Moneda.sol";

/// @title Caja
/// @notice Guarda lo que se debe a quien trabajó y lo que las personas recargan para pagar los servicios de la red.
/// Las monedas solo salen de dos formas: pagadas a la cuenta de una hoja o destruidas. No hay devoluciones, ni
/// barridos, ni forma de pagar a otra dirección.
contract Caja {
    struct Cobro {
        uint32 epoca;
        address cuenta;
        uint256 nuevas;
        uint256 uso;
        bytes32[] prueba;
    }

    struct Epoca {
        bytes32 raiz;
        uint256 resto;
    }

    address public immutable LIQUIDADOR;

    /// Raíz del árbol de pagos y monedas que quedan por cobrar de cada época.
    mapping(uint32 epoca => Epoca) public epocas;
    /// Cada cuenta cobra una sola vez por época.
    mapping(uint32 epoca => mapping(address cuenta => bool)) public cobrada;
    /// Monedas nuevas cobradas por cada cuenta. Las que vienen del uso no cuentan.
    mapping(address cuenta => uint256) public ganado;
    /// Épocas distintas en las que cada cuenta cobró monedas nuevas.
    mapping(address cuenta => uint32) public semanas;
    /// Suma de lo que queda por cobrar en todas las épocas.
    uint256 public comprometido;

    event EpocaAbierta(uint32 indexed epoca, bytes32 raiz, uint256 nuevas, uint256 uso, uint256 quemado);
    event Cobrado(uint32 indexed epoca, address indexed cuenta, uint256 nuevas, uint256 uso);

    error NoAutorizado();
    error EpocaRepetida();
    error RaizVacia();
    error FondosInsuficientes();
    error PruebaInvalida(uint256 posicion);

    constructor(address liquidador) {
        LIQUIDADOR = liquidador;
    }

    function _moneda() private view returns (Moneda) {
        return IConMoneda(LIQUIDADOR).MONEDA();
    }

    /// @notice Monedas recargadas que todavía no pagan ningún trabajo.
    function disponible() external view returns (uint256) {
        return _moneda().balanceOf(address(this)) - comprometido;
    }

    /// @notice Parte del uso de una época que se destruye: todo si al terminar la época la moneda estaba cerrada, el 30 %
    /// si ya estaba abierta.
    function quemaDe(uint32 e, uint256 uso) public view returns (uint256) {
        Moneda moneda = _moneda();
        return moneda.abiertaEn(moneda.inicioDeEpoca(uint256(e) + 1)) ? uso * 30 / 100 : uso;
    }

    /// @notice Ordena a quien quiere una silla: primero las épocas trabajadas y, si empatan, lo ganado.
    function merito(address cuenta) external view returns (uint256) {
        return uint256(semanas[cuenta]) * 2 ** 128 + ganado[cuenta];
    }

    /// @notice Aparta el bote de una época y destruye la parte del uso que toca.
    function abrirEpoca(uint32 e, bytes32 raiz, uint256 nuevas, uint256 uso) external {
        if (msg.sender != LIQUIDADOR) revert NoAutorizado();
        if (raiz == 0) revert RaizVacia();
        if (epocas[e].raiz != 0) revert EpocaRepetida();
        Moneda moneda = _moneda();
        uint256 quemado = quemaDe(e, uso);
        uint256 bote = nuevas + uso - quemado;
        epocas[e] = Epoca(raiz, bote);
        comprometido += bote;
        emit EpocaAbierta(e, raiz, nuevas, uso, quemado);
        if (quemado != 0) moneda.burn(quemado);
        if (moneda.balanceOf(address(this)) < comprometido) revert FondosInsuficientes();
    }

    /// @notice Paga una o varias hojas. Lo puede enviar cualquiera; cobra siempre la cuenta de la hoja.
    /// Se salta las ya pagadas, para que nadie estropee un envío de muchas cobrando una antes.
    function cobrar(Cobro[] calldata c) external {
        Moneda moneda = _moneda();
        for (uint256 i; i < c.length; ++i) {
            Cobro calldata x = c[i];
            if (cobrada[x.epoca][x.cuenta]) continue;
            Epoca storage ep = epocas[x.epoca];
            bytes32 raiz = ep.raiz;
            bytes32 hoja = keccak256(bytes.concat(keccak256(abi.encode(x.epoca, x.cuenta, x.nuevas, x.uso))));
            if (raiz == 0 || !MerkleProof.verifyCalldata(x.prueba, raiz, hoja)) revert PruebaInvalida(i);
            uint256 total = x.nuevas + x.uso;
            cobrada[x.epoca][x.cuenta] = true;
            ep.resto -= total; // cada época paga como mucho su propio bote
            comprometido -= total;
            if (x.nuevas != 0) {
                ganado[x.cuenta] += x.nuevas;
                ++semanas[x.cuenta];
            }
            emit Cobrado(x.epoca, x.cuenta, x.nuevas, x.uso);
            // La Moneda solo devuelve `true` o falla.
            // slither-disable-next-line unchecked-transfer
            moneda.transfer(x.cuenta, total);
        }
    }
}
