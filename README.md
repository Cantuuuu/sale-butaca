# Butaca

**[Cómo se usa](#cómo-se-usa)** · **[Taquilla](#taquilla-con-descuentos-y-efectivo)** · **[Puerta](#puerta)** · **[El dueño](#lo-que-ve-el-dueño)** · **[Cómo cuenta](#cómo-cuenta-y-cobra)** · **[Pruébalo](#pruébalo)** · **[Con Claude](#cámbialo-con-claude)** · **[Comandos](#comandos)** · **[Publicar](#para-publicarlo)**

[SALE](https://github.com/sale-mx/sale-modulo) cobra con CoDi en México: tu cliente acepta el cobro en la app de su banco, sin tarjeta ni terminal.
**Butaca** vende boletos con butaca numerada para teatros, foros y funciones escolares. El público escanea el QR del cartel, elige sus lugares en el mapa y paga; la taquilla vende en el mostrador con descuentos; la puerta deja pasar cada boleto una sola vez; y el dueño ve cuánto se vendió, quién vendió y a quién devolverle si una función se cancela.

No es otra app: vive en **SALE Cobros** (taquilla y puerta) y en **SALE Negocio** (el dueño), y en la pantalla que abre el QR del cartel (quien compra). Nunca cobra ni guarda datos de quien paga.

> Mapa de lo que SALE permite y lo que no, con lo que hizo Butaca en cada caso: [docs/frontera.md](docs/frontera.md). Tropiezos con la plantilla: [docs/fricciones.md](docs/fricciones.md).

## Cómo se usa

<p align="center">
  <img src="docs/capturas/publico-mapa.png" width="30%" alt="Mapa de butacas de una función: libres, ocupadas y las elegidas, con el total a pagar.">
</p>

1. El público escanea el **QR del cartel**. Si el QR está ligado a una obra, ve solo sus funciones.
2. Elige hasta **10 butacas** en el mapa (o cuántos lugares, en una sala de cupo general) y toca **Seguir**.
3. SALE le manda el cobro a su banco. Al pagar, se queda con **Tus boletos**: un QR por butaca y su folio de 6 caracteres. Si vuelve a escanear el QR del cartel, los encuentra.

La butaca se aparta **12 minutos** mientras paga. Si dos personas quieren la misma, solo una la consigue; a la otra se le avisa al momento.

## Taquilla, con descuentos y efectivo

<p align="center">
  <img src="docs/capturas/taquilla.png" width="30%" alt="Taquilla: butacas A2 y A3 elegidas, cada una con descuento Estudiante 50%, cotización de $100.00 y el botón Cobrar.">
</p>

En **SALE Cobros**, Butaca abre la taquilla: elige la función, toca las butacas (hasta 50), ponle a cada una su descuento y toca **Calcular total** y **Cobrar**. Antes de mandar el cobro enseña el **folio** para dárselo al cliente. Lo que el comercio marca como cobrado fuera de SALE (efectivo) queda como **Efectivo** y también deja entrar.

## Puerta

<p align="center">
  <img src="docs/capturas/puerta.png" width="30%" alt="Puerta: el contador Entraron 1 de 3, el campo de código o folio, el botón Leer con la cámara y los boletos del folio, uno ya entró y otro con el botón Dejar pasar.">
</p>

El equipo elige la función que está entrando y **lee el QR del boleto con la cámara**, o escribe el código o el **folio**. Cada boleto entra **una sola vez** y queda anotado quién lo dejó pasar. Si no entra, dice por qué: otra función, sin pagar, ya entró a las 16:20, función cancelada o "pagó sin butaca".

## Lo que ve el dueño

<p align="center">
  <img src="docs/capturas/panel-reporte.png" width="30%" alt="Reporte de una función: boletos vendidos, Entraron 1 de 3, ventas por QR, por persona del equipo y por descuento.">
</p>

| Qué                       | Cómo                                                                                                                                      |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| **Salas**                 | Cuadrícula de filas y lugares con zonas y pasillos, o cupo general (hasta 2,000). Una sala con boletos vendidos no se edita: se duplica   |
| **Obras y funciones**     | Fecha y hora, y un precio por zona de $1 a $50,000                                                                                       |
| **Descuentos**            | Por ejemplo "Estudiante 50%" (1 a 99%). Se desactivan, no se borran, para que los reportes conserven su nombre                            |
| **Tu equipo y tus QR**    | Ponle nombre a quien vende ("Lupita, taquilla") y liga cada QR a una obra                                                                |
| **Reporte por función**   | Vendidos, "Entraron n de m", ventas por QR, por persona y por descuento; lo pagado con SALE va aparte del efectivo                       |
| **Cancelar una función**  | Deja de vender, libera los apartados y la puerta no deja entrar. **Por devolver** lista cada pedido con folio, importe, método y QR       |
| **Pagó sin butaca**       | Si un pago llega tarde y la butaca ya es de otro, el dueño le elige otra en el mapa o le devuelve                                         |

SALE no devuelve dinero: la devolución la hace el dueño desde su banco o en efectivo, y en Butaca solo queda anotada con **Ya le devolví**.

## Cómo cuenta y cobra

- **El precio y el total los pone el servidor**, en centavos, con los precios y descuentos del momento. La taquilla manda el total que cotizó y, si algo cambió, se vuelve a cotizar antes de cobrar.
- **Sin dobles ventas:** cada butaca de cada función tiene un solo apartado a la vez, protegido por la base de datos.
- **Solo `payment.paid` (o `payment.closed_outside`) confirma un pedido.** Si el pago llega después de vencido el apartado y la butaca sigue libre, se reclama; si ya es de otro, el pedido queda "Pagó sin butaca".
- **Límites:** $50,000 por compra, 10 boletos al público y 50 en taquilla.
- **Qué guarda:** salas, obras, funciones, precios, descuentos, boletos y entradas, y los nombres de los QR. Nada de quien paga: el boleto se encuentra con un código aleatorio que vive en su celular (solo se guarda su huella) o con el folio.

> [!NOTE]
> Con una cuenta de prueba de SALE se cobra $0.01, pero los reportes enseñan el total real del pedido.

## Pruébalo

Necesitas [Docker](https://www.docker.com), [Go 1.27](https://go.dev), [Node 24](https://nodejs.org), [pnpm](https://pnpm.io), `make` y `bash` (en Windows, Git Bash).

1. Clona este repositorio.
2. Instala las pruebas: `cd e2e && pnpm install && pnpm exec playwright install chromium && cd ..`
3. Corre `make dev`.

Es SALE completo en tu computadora, con banco y dinero de mentira. En el tablero, **http://localhost:8780**, aceptas el cobro como si fueras el banco. En **http://localhost:8781/comercio** entra con `dueno@ejemplo.mx` y `desarrollo`: en **SALE Negocio** (`/panel`, Módulos → Butaca) crea una sala, una obra y una función; luego abre el QR de ejemplo para comprar y **SALE Cobros** para la taquilla y la puerta.

## Cámbialo con Claude

Butaca trae las mismas skills que la [plantilla](https://github.com/sale-mx/sale-modulo): revisan si se puede, lo planean, lo construyen con pruebas y lo revisan. Abre [Claude Code](https://claude.com/claude-code) en esta carpeta y pega:

```text
Lee README.md, CLAUDE.md y kit/contract/capabilities.md, y trabaja como dicen.

Lo que quiero en Butaca: [describe el cambio con tus palabras]
```

| Dónde                       | Qué                                                                                                               |
| --------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `sale.module.json`          | La ficha: nombre, ícono, pantallas, cámara y cómo la buscan los comercios                                         |
| `internal/butaca/`          | Salas, funciones, apartados, taquilla, puerta, reportes y devoluciones, cada uno con sus pruebas                  |
| `internal/butaca/screens/`  | El público (`customer`), la taquilla y puerta (`team`) y el dueño (`panel`)                                       |
| `migrations/`               | Sus tablas                                                                                                        |
| `e2e/`                      | Pruebas de punta a punta contra SALE, y las imágenes de este README                                               |
| `kit/`                      | El contrato y las piezas de la plantilla. Empieza por [lo que se puede y lo que no](kit/contract/capabilities.md) |

## Comandos

| Comando         | Para qué                                                                     |
| --------------- | ---------------------------------------------------------------------------- |
| `make dev`      | Levanta SALE y Butaca. `Ctrl+C` y otra vez `make run` para ver tus cambios   |
| `make check`    | Formato y errores comunes                                                    |
| `make test`     | Pruebas del servidor                                                         |
| `make conforme` | Revisa el contrato, con `make dev` corriendo                                 |
| `make e2e`      | Compras, taquilla, puerta y devoluciones completas en un navegador           |
| `make audit`    | Vulnerabilidades en dependencias                                             |
| `make capturas` | Vuelve a tomar las imágenes de este README, con datos de demostración        |
| `make registro` | Registra el módulo ya publicado con la llave que te dio SALE                 |
| `make publicar` | Publica en Google Cloud con `infra/produccion.env`. La primera vez crea todo |
| `make secreto`  | Guarda en Google Cloud el secreto que te contestó `make registro`            |
| `make kit`      | Trae la última versión del kit                                               |
| `make stop`     | Apaga SALE y olvida los datos de prueba                                      |

## Siempre al día

Cada día, la acción **actualizar** busca una versión nueva del kit y de SALE. Si las pruebas pasan, la guarda en `main`. Si no pasan, no cambia nada y GitHub avisa.

> [!IMPORTANT]
> Por eso **no se edita `kit/`**: se reemplaza completo.

## Para publicarlo

1. Que pasen `make check`, `make test`, `make e2e` y `make audit`.
2. Prepara dónde publicarlo: el `Dockerfile`, con https y PostgreSQL 18 o más nuevo. Antes de cada versión corre `/server migrate`.
3. La ficha ya trae lo que ve el comercio: [`icon.png`](icon.png), la página del módulo, las palabras con las que lo buscan y los giros (eventos y educación).
4. Pide una **llave de registro** a [sale@crucerlabs.com](mailto:sale@crucerlabs.com). Sirve para un módulo, una vez, y vence a los 30 días. Dile cuál es tu negocio en SALE: es el que podrá probarlo.
5. Publícalo con las direcciones de SALE de [kit/produccion.env](kit/produccion.env), tu `MODULE_DATABASE_URL` y `SALE_MODULE_SECRET`: ahí pon un secreto provisional tuyo (`echo "whsec_$(openssl rand -base64 32)"`), nunca el de `dev/env.sh`, que es público.
6. Corre `make registro DIRECCION=<la de tu módulo>` y pega la llave: te contesta el **secreto** una sola vez.
7. Cambia el provisional por ese secreto en tu servidor. **Nunca lo pongas en el repositorio.**

### En Google Cloud, con un comando

[`infra/publicar.sh`](infra/publicar.sh) hace los pasos 2, 5 y 7: Cloud Run para el servidor, con https; Cloud SQL con PostgreSQL 18 para los datos, y Secret Manager para las contraseñas.

**Sirve para muchos módulos.** Todos comparten una sola base (`modulos`), y cada uno tiene ahí su propia base, usuario y secretos (`butaca-database-url`, `butaca-sale-secret`). Copia `infra/produccion.env.example` como `infra/produccion.env` y pon tu proyecto.

1. Instala [gcloud](https://cloud.google.com/sdk/docs/install) y entra con `gcloud auth login`.
2. `make publicar`. La primera vez crea la base compartida (tarda unos 10 minutos); al final te dice la dirección del módulo.
3. `make registro DIRECCION=<la dirección del módulo>` y pega la llave.
4. `make secreto` y pega el secreto que te contestó. El módulo se reinicia con él.

Entra como **No verificado**: solo lo ve tu negocio hasta que SALE revisa el código, los datos que guarda y los servicios que usa. Solo aprueba módulos que cumplen [lo que permite la ley](kit/contract/legal.md). Si después cambias la ficha, pide a SALE que la apruebe y no quites rutas mientras tanto: todo está en [Cambiar la ficha](kit/contract/README.md#cambiar-la-ficha).

> [!NOTE]
> Por ahora las llaves son solo por invitación.

## Licencia

[MIT](LICENSE). Hecho a partir de la [plantilla de módulos de SALE](https://github.com/sale-mx/sale-modulo) (MIT). Las imágenes de este README son de las pantallas de este módulo. SALE es de sus dueños; este módulo no está afiliado a SALE.
