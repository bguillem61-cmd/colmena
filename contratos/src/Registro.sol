// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Fondo} from "./Fondo.sol";

/// @title Registro
/// @notice Lista pública de puertas y de ficheros aprobados. No guarda monedas, no manda sobre ningún otro contrato y
/// se puede sustituir por otro. Lo que se anuncia queda a la vista de todos para siempre, aunque luego se retire.
contract Registro {
    struct Anuncio {
        address quien;
        uint40 caduca;
        bytes32 clave;
        string dominio;
    }

    struct Aprobacion {
        bytes32 sha256_;
        uint40 cuando;
        string uri;
    }

    address public immutable FONDO;
    uint256 private immutable DIA;

    /// Fichero aprobado para cada cosa (un modelo, las reglas de un tipo de trabajo, el reparto entre todos...) y cuándo
    /// se aprobó, o 0 si nunca. Lo aprobado no cambia: cada versión nueva usa otro `que`.
    mapping(bytes32 que => Aprobacion) public aprobado;

    Anuncio[] private _anuncios;
    mapping(address quien => uint256) private _lugar; // posición en la lista más 1; 0 = no está

    event Anunciado(address indexed quien, bytes32 clave, string dominio, uint40 caduca);
    event Retirado(address indexed quien);
    event Aprobado(bytes32 indexed que, bytes32 sha256_, string uri);

    error NoAutorizado();
    error ClaveVacia();
    error DominioInvalido();
    error SinAnuncio();
    error YaAprobado();

    /// @param fondo el Fondo de la moneda; su plazo fijo de 7 DIA dice cuánto dura un DIA aquí.
    constructor(address fondo) {
        FONDO = fondo;
        DIA = Fondo(payable(fondo)).getMinDelay() / 7;
    }

    /// @notice Anuncia o renueva la puerta de quien llama. Caduca a los 90 DIA.
    /// @param dominio opcional. Solo nombres con letras: nunca una dirección de internet, que señalaría una casa.
    function anunciar(bytes32 clave, string calldata dominio) external {
        if (clave == 0) revert ClaveVacia();
        if (!_dominioValido(bytes(dominio))) revert DominioInvalido();
        uint40 caduca = uint40(block.timestamp + 90 * DIA);
        uint256 lugar = _lugar[msg.sender];
        if (lugar == 0) {
            _anuncios.push(Anuncio(msg.sender, caduca, clave, dominio));
            _lugar[msg.sender] = _anuncios.length;
        } else {
            _anuncios[lugar - 1] = Anuncio(msg.sender, caduca, clave, dominio);
        }
        emit Anunciado(msg.sender, clave, dominio, caduca);
    }

    /// @notice Quita el anuncio propio de la lista.
    function retirar() external {
        uint256 lugar = _lugar[msg.sender];
        if (lugar == 0) revert SinAnuncio();
        uint256 ultimo = _anuncios.length;
        if (lugar != ultimo) {
            Anuncio memory a = _anuncios[ultimo - 1];
            _anuncios[lugar - 1] = a;
            _lugar[a.quien] = lugar;
        }
        _anuncios.pop();
        delete _lugar[msg.sender];
        emit Retirado(msg.sender);
    }

    /// @notice Aprueba un fichero por su sha256 y apunta la hora. Solo el Fondo, tras su anuncio público de 7 DIA, y una
    /// sola vez para cada `que`: así una aprobación vieja sin ejecutar no puede pisar a otra más nueva.
    function aprobar(bytes32 que, bytes32 sha256_, string calldata uri) external {
        if (msg.sender != FONDO) revert NoAutorizado();
        if (aprobado[que].cuando != 0) revert YaAprobado();
        aprobado[que] = Aprobacion(sha256_, uint40(block.timestamp), uri);
        emit Aprobado(que, sha256_, uri);
    }

    /// @notice Anuncios vigentes entre las posiciones `desde` y `desde + n`, sin incluir la última.
    /// @return lista solo los que no han caducado.
    /// @return total posiciones que hay; se ha terminado cuando `desde + n >= total`.
    function pagina(uint256 desde, uint256 n) external view returns (Anuncio[] memory lista, uint256 total) {
        total = _anuncios.length;
        uint256 hasta = desde >= total ? desde : n > total - desde ? total : desde + n;
        uint256 vigentes;
        for (uint256 i = desde; i < hasta; ++i) {
            if (_anuncios[i].caduca > block.timestamp) ++vigentes;
        }
        lista = new Anuncio[](vigentes);
        uint256 k;
        for (uint256 i = desde; i < hasta; ++i) {
            if (_anuncios[i].caduca > block.timestamp) lista[k++] = _anuncios[i];
        }
    }

    /// @dev Vacío, o partes de letras minúsculas, cifras y guiones separadas por puntos. La última parte empieza por
    /// letra: así no cabe una dirección numérica.
    function _dominioValido(bytes calldata d) private pure returns (bool) {
        if (d.length == 0) return true;
        if (d.length > 253) return false;
        bytes1 antes = ".";
        bool hayPunto;
        bool empiezaPorLetra;
        for (uint256 i; i < d.length; ++i) {
            bytes1 c = d[i];
            if (c == "." || c == "-") {
                if (antes == "." || (antes == "-" && c == ".")) return false;
                if (c == ".") hayPunto = true;
            } else {
                bool letra = c >= "a" && c <= "z";
                if (!letra && !(c >= "0" && c <= "9")) return false;
                if (antes == ".") empiezaPorLetra = letra;
            }
            antes = c;
        }
        return hayPunto && empiezaPorLetra && antes != "." && antes != "-";
    }
}
