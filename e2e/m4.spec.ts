import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";
import { openCustomerScreen, openMerchantScreen, openTeamScreen, pay, payAsTeam } from "./sale";

test.use({ trace: "off" });

function startsAt(hours: number) {
  const date = new Date(Date.now() + hours * 60 * 60 * 1000);
  const part = (value: number) => String(value).padStart(2, "0");
  return `${date.getUTCFullYear()}-${part(date.getUTCMonth() + 1)}-${part(date.getUTCDate())}T${part(date.getUTCHours())}:${part(date.getUTCMinutes())}`;
}

async function createHall(panel: ReturnType<Page["frameLocator"]>, name: string) {
  await panel.getByLabel("Nombre de la sala").fill(name);
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await expect(panel.getByRole("heading", { name })).toBeVisible();
}

async function createShow(panel: ReturnType<Page["frameLocator"]>, title: string) {
  await panel.getByLabel("Título de la obra").fill(title);
  await panel.getByRole("button", { name: "Agregar obra" }).click();
  await expect(panel.locator("#shows")).toContainText(title);
}

async function createPerformance(
  panel: ReturnType<Page["frameLocator"]>,
  title: string,
  hall: string,
  starts: number,
) {
  await panel.locator("#performance-show").selectOption({ label: title });
  await panel.locator("#performance-hall").selectOption({ label: hall });
  await panel.getByLabel("Fecha y hora").fill(startsAt(starts));
  await panel.getByLabel("General, en pesos").fill("20.00");
  await panel.getByRole("button", { name: "Crear función" }).click();
  await expect(
    panel.locator("article.function-card").filter({ hasText: title }).getByRole("button", {
      name: "Ver vendidos",
    }),
  ).toBeVisible();
}

async function reopenCustomer(page: Page) {
  await page.goto("/p/q/ejemploqrbutaca");
  const phone = page.getByLabel("Tu número de celular");
  if (await phone.isVisible().catch(() => false)) {
    await phone.fill(`55${String(Date.now()).slice(-8)}`);
    await page.getByRole("button", { name: "Continuar" }).click();
  }
  await expect(page.locator("iframe")).toBeVisible();
  const customer = page.frameLocator("iframe");
  await expect(customer.getByRole("heading", { name: "Tus boletos" })).toBeVisible();
  return customer;
}

test("un pedido sin boletos solo ofrece la devolución", async ({ browser }) => {
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");
  const stamp = String(Date.now());
  const hallName = `Sala cupo ${stamp}`;
  const showTitle = `Cupo ${stamp}`;
  await createHall(panel, hallName);
  await createShow(panel, showTitle);
  await createPerformance(panel, showTitle, hallName, 2);

  await owner.route("**/api/panel/performances/**", async (route) => {
    const pathname = new URL(route.request().url()).pathname;
    if (route.request().method() !== "GET" || pathname.split("/").length !== 5) {
      await route.continue();
      return;
    }
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: "on_sale",
        sold_count: 1,
        admitted_count: 0,
        paid_count: 1,
        paid_total_cents: 2000,
        outside_count: 0,
        outside_total_cents: 0,
        tickets: [],
        by_point: [],
        by_member: [],
        by_discount: [],
        needs_seat: [
          {
            order_id: "018e3a59-31ad-7b30-9a34-6e2ae10d3a99",
            folio: "GEN234",
            missing_seats: 1,
            total_cents: 2000,
            tickets: [],
          },
        ],
        refunds: [],
      }),
    });
  });
  await panel
    .locator("article.function-card")
    .filter({ hasText: showTitle })
    .getByRole("button", { name: "Ver vendidos" })
    .click();
  const order = panel.locator("#needs-seat article").filter({ hasText: "GEN234" });
  await expect(order).toBeVisible();
  await expect(order.getByRole("button")).toHaveCount(1);
  await expect(order.getByRole("button", { name: "Devolverle" })).toBeVisible();

  await ownerContext.close();
});

test("explica las devoluciones y no ofrece retomar un pago cancelado", async ({ browser }) => {
  const customerContext = await browser.newContext();
  await customerContext.addInitScript(() => {
    const installID = new URLSearchParams(location.search).get("install_id");
    if (installID) localStorage.setItem(`butaca:${installID}`, JSON.stringify(["token-demo"]));
  });
  await customerContext.route("**/api/my-orders", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        orders: [
          {
            status: "held",
            performance_status: "cancelled",
            refund_requested: false,
            show_title: "Función pendiente cancelada",
            hall_name: "Sala",
            starts_at: "2026-12-16T20:00:00Z",
            folio: "CAN234",
            tickets: [],
          },
          {
            status: "paid",
            performance_status: "cancelled",
            refund_requested: false,
            show_title: "Función pagada cancelada",
            hall_name: "Sala",
            starts_at: "2026-12-16T20:00:00Z",
            folio: "PAG234",
            tickets: [],
          },
          {
            status: "paid",
            performance_status: "on_sale",
            refund_requested: true,
            show_title: "Devolución pendiente",
            hall_name: "Sala",
            starts_at: "2026-12-16T20:00:00Z",
            folio: "REF234",
            tickets: [
              {
                label: "A1",
                zone: 1,
                zone_name: "General",
                price_cents: 2000,
                discount_name: "",
                discount_percent: 0,
                code: "DEMO-TICKET-CODE",
                has_seat: true,
              },
            ],
          },
        ],
      }),
    });
  });
  const customerPage = await customerContext.newPage();
  const customer = await openCustomerScreen(customerPage, "butaca");
  await expect(customer.locator(".order-card")).toHaveCount(3);

  const unpaid = customer.locator(".order-card").filter({ hasText: "Función pendiente cancelada" });
  await expect(unpaid).toContainText("Función cancelada.");
  await expect(unpaid).not.toContainText("Pide tu devolución");
  await expect(unpaid.getByRole("button")).toHaveCount(0);

  const paid = customer.locator(".order-card").filter({ hasText: "Función pagada cancelada" });
  await expect(paid).toContainText("Función cancelada. Pide tu devolución con tu folio PAG234.");

  const refund = customer.locator(".order-card").filter({ hasText: "Devolución pendiente" });
  await expect(refund).toContainText(
    "Esta compra se va a devolver. Pide tu devolución con tu folio REF234.",
  );
  await expect(refund.locator(".ticket-card")).toHaveCount(0);
  await expect(refund.getByRole("img", { name: /QR de boleto/ })).toHaveCount(0);

  await customerContext.close();
});

test("nombra a la persona de taquilla y la incluye en el reporte", async ({ browser }) => {
  const stamp = String(Date.now());
  const hallName = `Sala equipo ${stamp}`;
  const showTitle = `Equipo ${stamp}`;
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");
  await createHall(panel, hallName);
  await createShow(panel, showTitle);
  await createPerformance(panel, showTitle, hallName, 2);

  const teamContext = await browser.newContext();
  const cashier = await teamContext.newPage();
  const team = await openTeamScreen(cashier, "butaca");
  const performance = team.locator("article.function-card").filter({ hasText: showTitle });
  await performance.getByRole("button", { name: "Vender boletos" }).click();
  await team.getByRole("button", { name: /Fila A, butaca A1/ }).click();
  await team.getByRole("button", { name: "Calcular total" }).click();
  await expect(team.locator("#quote-total")).toHaveText("Total: $20.00");
  await team.getByRole("button", { name: "Cobrar" }).click();
  await team.getByRole("button", { name: "Continuar al cobro" }).click();
  await payAsTeam(cashier);

  await owner.reload();
  await expect(panel.locator("#team-members article").first()).toBeVisible();
  const member = panel.locator("#team-members article").first();
  await member.locator("input").fill("Lupita, taquilla");
  await member.getByRole("button", { name: "Guardar nombre" }).click();
  await expect(panel.locator("#team-members")).toContainText("Lupita, taquilla");

  const ownerPerformance = panel.locator("article.function-card").filter({ hasText: showTitle });
  await ownerPerformance.getByRole("button", { name: "Ver vendidos" }).click();
  await expect(panel.locator("#admission-count")).toHaveText("Entraron 0 de 1");
  await expect(panel.locator("#sales-by-member")).toContainText("Lupita, taquilla");
  await expect(panel.locator("#sales-by-member")).toContainText("Vendió 1 por $20.00");

  await ownerContext.close();
  await teamContext.close();
});

test("el QR ligado abre solo las funciones de su obra", async ({ browser }) => {
  const stamp = String(Date.now());
  const hallName = `Sala QR ${stamp}`;
  const linkedShow = `Obra ligada ${stamp}`;
  const otherShow = `Otra obra ${stamp}`;
  const emptyShow = `Sin funciones ${stamp}`;
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");
  await createHall(panel, hallName);
  await createShow(panel, linkedShow);
  await createShow(panel, otherShow);
  await createShow(panel, emptyShow);
  await createPerformance(panel, linkedShow, hallName, 2);
  await createPerformance(panel, otherShow, hallName, 3);

  const teamContext = await browser.newContext();
  const cashier = await teamContext.newPage();
  await openTeamScreen(cashier, "butaca");
  await owner.reload();
  const point = panel.locator("#panel-points article").first();
  await expect(point).toBeVisible();
  const showSelect = point.locator("select");
  const linkedRequest = owner.waitForResponse(
    (response) =>
      response.url().includes("/api/panel/points/") &&
      response.url().endsWith("/show") &&
      response.request().method() === "PUT",
  );
  await showSelect.selectOption({ label: linkedShow });
  expect((await linkedRequest).ok()).toBeTruthy();

  const customerContext = await browser.newContext();
  const customerPage = await customerContext.newPage();
  const customer = await openCustomerScreen(customerPage, "butaca");
  await expect(customer.getByText(linkedShow)).toBeVisible();
  await expect(customer.getByText(otherShow)).toHaveCount(0);
  await customer
    .locator("article.function-card")
    .filter({ hasText: linkedShow })
    .getByRole("button", { name: "Elegir boletos" })
    .click();
  await expect(customer.getByRole("button", { name: /Fila A, butaca A1/ })).toBeVisible();

  const emptyShowRequest = owner.waitForResponse(
    (response) =>
      response.url().includes("/api/panel/points/") &&
      response.url().endsWith("/show") &&
      response.request().method() === "PUT",
  );
  await showSelect.selectOption({ label: emptyShow });
  expect((await emptyShowRequest).ok()).toBeTruthy();
  const emptyContext = await browser.newContext();
  const emptyPage = await emptyContext.newPage();
  await emptyPage.addInitScript(() => {
    const state = window as typeof window & { saleReadyCount: number };
    state.saleReadyCount = 0;
    window.addEventListener("message", (event) => {
      if ((event.data as { type?: string })?.type === "sale:ready") state.saleReadyCount += 1;
    });
  });
  const noFunctions = await openCustomerScreen(emptyPage, "butaca");
  await expect(noFunctions.locator("#performances")).toHaveText(
    "Esta obra no tiene funciones a la venta.",
  );
  expect(
    await emptyPage.evaluate(
      () => (window as typeof window & { saleReadyCount: number }).saleReadyCount,
    ),
  ).toBe(0);

  const unlinkRequest = owner.waitForResponse(
    (response) =>
      response.url().includes("/api/panel/points/") &&
      response.url().endsWith("/show") &&
      response.request().method() === "PUT",
  );
  await showSelect.selectOption({ label: "Sin obra" });
  expect((await unlinkRequest).ok()).toBeTruthy();
  await ownerContext.close();
  await teamContext.close();
  await customerContext.close();
  await emptyContext.close();
});

test("cancela una función, registra la devolución y oculta el QR", async ({ browser }) => {
  const stamp = String(Date.now());
  const hallName = `Sala cancelada ${stamp}`;
  const showTitle = `Cancelada ${stamp}`;
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");
  await createHall(panel, hallName);
  await createShow(panel, showTitle);
  await createPerformance(panel, showTitle, hallName, 2);

  const customerContext = await browser.newContext();
  const customerPage = await customerContext.newPage();
  const customer = await openCustomerScreen(customerPage, "butaca");
  await customer
    .locator("article.function-card")
    .filter({ hasText: showTitle })
    .getByRole("button", { name: "Elegir boletos" })
    .click();
  await customer.getByRole("button", { name: /Fila A, butaca A1/ }).click();
  await customer.getByRole("button", { name: "Seguir con $20.00" }).click();
  await pay(customerPage);
  const tickets = await reopenCustomer(customerPage);
  const order = tickets.locator(".order-card").filter({ hasText: showTitle });
  const folio = (await order.getByText(/^Folio /).innerText()).replace(/^Folio\s+/, "");

  const ownerPerformance = panel.locator("article.function-card").filter({ hasText: showTitle });
  await panel.locator("body").evaluate((body) => {
    const frameWindow = body.ownerDocument.defaultView;
    if (!frameWindow) throw new Error("No se encontró la ventana del panel.");
    frameWindow.confirm = () => true;
  });
  const cancelResponsePromise = owner.waitForResponse(
    (response) =>
      response.url().includes("/api/panel/performances/") &&
      response.url().endsWith("/cancel") &&
      response.request().method() === "POST",
  );
  await ownerPerformance.getByRole("button", { name: "Cancelar función" }).click();
  expect((await cancelResponsePromise).status()).toBe(200);
  await expect(ownerPerformance).toContainText("Función cancelada.");
  const salesResponsePromise = owner.waitForResponse(
    (response) =>
      response.url().includes("/api/panel/performances/") &&
      response.request().method() === "GET" &&
      !response.url().endsWith("/map"),
  );
  await ownerPerformance.getByRole("button", { name: "Ver vendidos" }).click();
  const salesResponse = await salesResponsePromise;
  expect(salesResponse.status()).toBe(200);
  const sales = await salesResponse.json();
  expect(sales.status).toBe("cancelled");
  expect(sales.refunds?.length).toBe(1);
  await expect(panel.locator("#report-status")).toHaveText("Función cancelada.");
  const refund = panel.locator("#refunds-pending").getByRole("button", { name: "Ya le devolví" });
  await expect(refund).toBeVisible();
  await refund.click();
  await expect(panel.locator("#refunds-done")).toContainText(folio);

  const teamContext = await browser.newContext();
  const doorPage = await teamContext.newPage();
  const door = await openTeamScreen(doorPage, "butaca");
  await door.getByRole("tab", { name: "Puerta" }).click();
  const option = door.locator("#door-performance option").filter({ hasText: showTitle });
  const performanceID = await option.getAttribute("value");
  if (!performanceID) throw new Error("No apareció la función cancelada en Puerta.");
  await door.locator("#door-performance").selectOption(performanceID);
  await door.locator("#door-code").fill(folio);
  await door.locator("#door-code").press("Enter");
  await expect(door.locator("#door-result")).toHaveText("Esta función se canceló.");

  const canceledTickets = await reopenCustomer(customerPage);
  const canceledOrder = canceledTickets.locator(".order-card").filter({ hasText: showTitle });
  await expect(canceledOrder).toContainText(
    `Función cancelada. Pide tu devolución con tu folio ${folio}.`,
  );
  await expect(canceledOrder.locator(".ticket-card")).toHaveCount(0);
  await expect(canceledOrder.getByRole("img", { name: /QR de boleto/ })).toHaveCount(0);

  await ownerContext.close();
  await customerContext.close();
  await teamContext.close();
});
