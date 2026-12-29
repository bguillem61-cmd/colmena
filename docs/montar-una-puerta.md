# Montar tu propia puerta

Una puerta es un servidor de entrada. Reparte trabajos y preguntas cerradas. No puede cambiar los pagos. No hay que pedir
permiso.

Las preguntas te llegan cerradas y no tienes la clave. Pero tu puerta también enseña la página web, y quien la cambiara
podría leer lo que la gente escribe en ella. Por eso la página dice quién lleva la puerta antes de la primera pregunta.

1. Necesitas un servidor con Linux, 2 GB de memoria y los puertos 80 y 443 abiertos.
2. Descarga el programa y arráncalo:

   ```bash
   sudo ./red servidor --puerta --datos /var/lib/red
   ```

   Añade `--responsable "Tu nombre o el de tu entidad"`. Si no, la página dirá que no se sabe quién la lleva.
3. El programa pide solo un certificado para tu dirección y empieza a funcionar.
4. Para que otros te encuentren, anúnciala en el contrato `Registro` o comparte su dirección.

Tú verás direcciones de internet y horas de conexión. Si guardas esos datos, la ley te hace responsable de ellos.
