# Butaca

Butaca te ayuda a organizar funciones de teatro y eventos: configura salas, publica obras y horarios, vende boletos y registra entradas. SALE presenta y procesa los pagos; las devoluciones las haces tú desde tu banco o en efectivo.

Mapa de límites y hallazgos: [FRONTERA.md](FRONTERA.md).

## Público

Quien escanea el QR del cartel puede elegir una función, seleccionar butacas y pagar desde SALE. En el panel puedes ligar cada QR a una obra para abrir sus funciones directamente.

![Mapa de butacas para elegir boletos](docs/butaca-publico-mapa.png)

## Taquilla

Tu equipo puede elegir una función, seleccionar butacas, aplicar descuentos y proponer el total a SALE. Butaca registra la venta cuando SALE avisa que se pagó, incluso si el pago fue en efectivo.

![Selección de butacas en taquilla](docs/butaca-taquilla.png)

## Puerta

El equipo busca un folio o escanea el QR de cada boleto para verificarlo y registrar la entrada. Si una función se canceló, Butaca avisa antes de admitir el boleto.

## Panel

Configura salas, obras, funciones, descuentos, nombres del equipo y enlaces entre QR y obras. Revisa boletos vendidos, entradas, ventas por QR, por persona y con descuento. También puedes cancelar funciones, llevar el seguimiento de devoluciones manuales y asignar butacas pendientes.

![Reporte de una función en el panel](docs/butaca-panel-reporte.png)

Para regenerar estas capturas con datos de demostración, deja `make dev` corriendo y ejecuta:

```sh
cd e2e && BUTACA_DOCS=1 pnpm exec playwright test docs.spec.ts
```

## Revisión de la ficha por SALE

`sale.module.json` describe las pantallas y los eventos que Butaca necesita. SALE revisa la ficha, el código, los datos que guarda y los servicios que usa antes de verificar el módulo. Butaca no recibe datos de tarjetas ni mueve dinero: SALE gestiona el pago y avisa cuando se completa.

## Probarlo con `make dev`

Necesitas [Docker](https://www.docker.com), [Go 1.27](https://go.dev), [Node 24](https://nodejs.org) y [pnpm](https://pnpm.io).

1. Corre `make dev` y abre **http://localhost:8780**.
2. En el tablero de SALE, entra como comercio a Butaca y crea una sala, una obra y una función.
3. Abre la pantalla pública para elegir butaca y termina el pago con el banco de prueba.
4. Entra a Taquilla para hacer una venta de equipo y a Puerta para admitir un boleto por folio o QR.
5. Vuelve al Panel para consultar el reporte y revisar las devoluciones.

Los pagos de prueba no mueven dinero real. Deja `make dev` corriendo mientras pruebas el módulo.

## Comandos

| Comando         | Para qué                                                                      |
| --------------- | ----------------------------------------------------------------------------- |
| `make dev`      | Levanta SALE y tu módulo. `Ctrl+C` y otra vez `make run` para ver tus cambios |
| `make check`    | Formato y errores comunes                                                     |
| `make test`     | Pruebas de tu servidor                                                        |
| `make conforme` | Revisa el contrato, con `make dev` corriendo                                  |
| `make registro` | Registra tu módulo ya publicado con la llave que te dio SALE                  |
| `make e2e`      | Contrato y pagos completos en un navegador                                    |
| `make capturas` | Toma en `capturas/` tus pantallas para el README                              |
| `make audit`    | Vulnerabilidades en dependencias                                              |
| `make kit`      | Trae la última versión del kit y te dice qué copiar de lo demás               |
| `make stop`     | Apaga SALE y olvida los datos de prueba de todos tus módulos                  |

`make conforme` revisa la ficha y el ícono como SALE, menos lo que solo ve el registro: que el `id` y el nombre estén libres y que tu dirección sea https en internet. En `make dev` tu módulo sale como verificado y hecho por SALE; en SALE de verdad empieza "No verificado" y con tu nombre.

Cada módulo tiene su propia base, pero SALE atiende a uno a la vez: al último en el que corriste `make dev`. Antes, detén el `make run` del otro; si se te olvida, `make` te avisa.

## Para publicarlo

1. Que pasen `make check`, `make test`, `make e2e` y `make audit`.
2. Prepara dónde publicarlo: el `Dockerfile`, con https y PostgreSQL 18 o más nuevo. Antes de cada versión corre `/server migrate`.
3. Completa la ficha para que los comercios te encuentren: un `icon.png` cuadrado (de 128 a 512 px, hasta 256 KB), tu página (`website`), hasta 10 palabras con las que te buscarían (`keywords`) y los giros para los que sirves (`business_types`; sin ninguno, sirves a cualquier negocio).
4. Pide una **llave de registro** a [sale@crucerlabs.com](mailto:sale@crucerlabs.com). Sirve para un módulo, una vez, y vence a los 30 días. Dile también cuál es tu negocio en SALE: es el que podrá probarlo.
5. Publícalo con las direcciones de SALE de [kit/produccion.env](kit/produccion.env), tu `MODULE_DATABASE_URL` y `SALE_MODULE_SECRET`. En este último pon por ahora un secreto provisional tuyo (`whsec_` y base64, por ejemplo `echo "whsec_$(openssl rand -base64 32)"`). No uses el de `dev/env.sh`: es público y cualquiera podría mandarte pagos falsos.
6. Corre `make registro DIRECCION=<la de tu módulo>` y pega la llave: te contesta el **secreto** una sola vez.
7. Cambia el provisional por ese secreto en `SALE_MODULE_SECRET` de tu servidor. **Nunca lo pongas en el repositorio.**

Si tu PostgreSQL también guarda otras bases, dale a tu módulo su propio usuario, con permisos solo sobre la suya. En Cloud SQL, el que crea `gcloud sql users create` tiene permisos sobre todas: crea el tuyo con SQL.

En Git Bash, `gcloud` recibe `/server` como `C:/Program Files/Git/server`: empieza ese comando con `MSYS2_ARG_CONV_EXCL="/server"` y escribe `/server` aparte, no pegado a `=` (con `MSYS_NO_PATHCONV=1`, `gcloud` deja de funcionar).

Si un comando es largo, guarda sus partes en variables cortas (`MODULO=…`) antes de pegarlo: una línea larga se puede partir al pegarla.

Entra como **No verificado**: lo ven tu negocio y los que SALE le asigne a tu cuenta de creador. Cuando SALE revisa el código, los datos que guarda y los servicios que usa, lo verifica y lo ven todos. Solo aprueba módulos que cumplen [lo que permite la ley](kit/contract/legal.md). Si SALE quita un negocio de tu lista, se le apaga y deja de mandarte sus eventos.

Si después cambias la ficha (nombre, ícono, pantallas, eventos o lo que pides), publícala y pide a SALE que la apruebe, al mismo correo: hasta entonces usa la que ya tiene. Desde que lo pides hasta que la aplica, no la vuelvas a publicar, y no quites ni muevas rutas. Si cambias de dirección o se filtra tu secreto, también se lo pides por ahí. **Nunca mandes una llave ni un secreto** por correo, en un issue ni en el chat. Todo esto, en [Cambiar la ficha](kit/contract/README.md#cambiar-la-ficha).

> [!NOTE]
> Por ahora las llaves son solo por invitación.

## Licencia

El código de Butaca está bajo la licencia [MIT](LICENSE). El nombre, el logo y las ilustraciones de SALE no forman parte de este proyecto. La imagen `ghcr.io/sale-mx/sale-dev` sirve solo para desarrollar y probar módulos.
