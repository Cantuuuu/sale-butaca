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
  await team.locator("#sale-section").screenshot({
    path: "../docs/butaca-taquilla.png",
  });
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
  await panel.locator("#sales-detail").screenshot({
    path: "../docs/butaca-panel-reporte.png",
    mask: [panel.locator("#sales-by-member"), panel.locator("#sold-tickets")],
  });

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
  await customer.locator("#seat-selection").screenshot({
    path: "../docs/butaca-publico-mapa.png",
  });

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
  await ownerPerformance.getByRole("button", { name: "Ver vendidos" }).click();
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
