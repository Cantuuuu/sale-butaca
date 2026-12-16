import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";
import {
  expectFits,
  openCustomerScreen,
  openMerchantScreen,
  openTeamScreen,
  pay,
  payAsTeam,
} from "./sale";

test.use({ trace: "off" });

function dateTimeFromNow(hours: number) {
  const date = new Date(Date.now() + hours * 60 * 60 * 1000);
  const part = (value: number) => String(value).padStart(2, "0");
  return `${date.getUTCFullYear()}-${part(date.getUTCMonth() + 1)}-${part(date.getUTCDate())}T${part(date.getUTCHours())}:${part(date.getUTCMinutes())}`;
}

function doorDateTime() {
  return dateTimeFromNow(2);
}

async function reopenCustomerScreen(page: Page) {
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

test("vende dos butacas y las muestra al volver a abrir el QR", async ({
  page,
  browser,
}, testInfo) => {
  const stamp = String(Date.now());
  const hallName = `Sala ${stamp}`;
  const showTitle = `La noche ${stamp}`;
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");

  await panel.getByLabel("Nombre de la sala").fill(hallName);
  await panel.getByLabel("Filas").fill("2");
  await panel.getByLabel("Lugares por fila").fill("3");
  await panel.getByRole("button", { name: "Zona 2" }).click();
  await panel.getByRole("button", { name: "Fila B, lugar 1, zona 1" }).click();
  await panel.getByRole("button", { name: "Pasillo" }).click();
  await panel.getByRole("button", { name: "Fila A, lugar 3, zona 1" }).click();
  await panel.getByLabel("Filas").fill("3");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("4");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await expect(panel.getByRole("button", { name: "Fila B, lugar 1, zona 2" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila A, lugar 3, pasillo" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila C, lugar 4, zona 1" })).toBeVisible();
  await panel.getByLabel("Filas").fill("2");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("2");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await expect(panel.getByRole("button", { name: "Fila B, lugar 1, zona 2" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila A, lugar 3, pasillo" })).toHaveCount(0);
  await panel.getByLabel("Filas").fill("3");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("4");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await expect(panel.getByRole("button", { name: "Fila B, lugar 1, zona 2" })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Fila C, lugar 4, zona 1" })).toBeVisible();
  await panel.getByRole("button", { name: "Pasillo" }).click();
  await panel.getByRole("button", { name: "Fila A, lugar 3, zona 1" }).click();
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await expect(panel.getByRole("heading", { name: hallName })).toBeVisible();

  const renamedHall = `${hallName} renovada`;
  await panel
    .locator("#halls article.hall-card")
    .filter({ hasText: hallName })
    .getByRole("button", { name: "Editar" })
    .click();
  await panel.getByLabel("Nombre de la sala").fill(renamedHall);
  await panel.getByRole("button", { name: "Guardar cambios" }).click();
  await expect(panel.getByRole("heading", { name: renamedHall })).toBeVisible();

  await panel.getByLabel("Título de la obra").fill(showTitle);
  await panel.getByRole("button", { name: "Agregar obra" }).click();
  await expect(panel.locator("#shows").getByText(showTitle)).toBeVisible();
  await panel.locator("#performance-show").selectOption({ label: showTitle });
  await panel.locator("#performance-hall").selectOption({ label: renamedHall });
  await panel.getByLabel("Fecha y hora").fill(doorDateTime());
  await panel.getByLabel("General, en pesos").fill("20.00");
  await panel.getByLabel("Zona 2, en pesos").fill("20.00");
  await panel.getByRole("button", { name: "Crear función" }).click();
  const ownerPerformance = panel.locator("article.function-card").filter({ hasText: showTitle });
  await expect(ownerPerformance.getByRole("button", { name: "Ver vendidos" })).toBeVisible();

  let failedCustomerSession = false;
  await page.route("**/api/customer/session", async (route) => {
    if (failedCustomerSession) {
      await route.continue();
      return;
    }
    failedCustomerSession = true;
    await route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({ error: "No pudimos abrir tus boletos." }),
    });
  });
  const customer = await openCustomerScreen(page, "butaca");
  await expect(customer.locator("#problem")).toContainText("No pudimos abrir tus boletos.");
  await expect(customer.locator("#retry")).toBeVisible();
  await customer.locator("#retry").click();
  await expect(customer.getByText(showTitle)).toBeVisible();
  await page.unroute("**/api/customer/session");
  await expect(customer.getByText(showTitle)).toBeVisible();
  const customerPerformance = customer
    .locator("article.function-card")
    .filter({ hasText: showTitle });
  await customerPerformance.getByRole("button", { name: "Elegir boletos" }).click();
  await expect(customer.locator("#seat-selection")).toBeVisible();
  await customer.getByRole("button", { name: "Ver otras funciones" }).click();
  await expect(customer.locator("#seat-selection")).toBeHidden();
  await customerPerformance.getByRole("button", { name: "Elegir boletos" }).click();
  await customer.getByRole("button", { name: /Fila A, butaca A1/ }).click();
  await customer.getByRole("button", { name: /Fila A, butaca A2/ }).click();
  await customer.getByRole("button", { name: "Seguir con $40.00" }).click();
  await pay(page);

  const salesButton = ownerPerformance.getByRole("button", { name: "Ver vendidos" });
  await expect
    .poll(
      async () => {
        await salesButton.click();
        return panel.locator("#sold-count").innerText();
      },
      { timeout: 30_000 },
    )
    .toBe("2 boletos vendidos");

  let customerTickets = await reopenCustomerScreen(page);
  await expect
    .poll(
      async () => {
        customerTickets = await reopenCustomerScreen(page);
        return customerTickets.getByRole("img", { name: /QR de boleto/ }).count();
      },
      { timeout: 30_000, intervals: [500, 1000, 2000] },
    )
    .toBe(2);
  await expect(customerTickets.getByRole("heading", { name: "Tus boletos" })).toBeVisible();
  const folioText = await customerTickets
    .locator(".order-card")
    .getByText(/^Folio /)
    .innerText();
  const folio = folioText.replace(/^Folio\s+/, "");
  await expect(customerTickets.locator(".ticket-card p")).toHaveText([
    "Zona 1: General · $20.00",
    "Zona 1: General · $20.00",
  ]);
  const ticketScreenshot = testInfo.outputPath("butaca-tus-boletos.png");
  await customerTickets.locator("#my-orders").screenshot({
    path: ticketScreenshot,
    mask: [customerTickets.getByRole("img", { name: /QR de boleto/ })],
  });

  const doorContext = await browser.newContext();
  const doorPage = await doorContext.newPage();
  const door = await openTeamScreen(doorPage, "butaca");
  await door.getByRole("tab", { name: "Puerta" }).click();
  const doorPerformanceOption = door
    .locator("#door-performance option")
    .filter({ hasText: showTitle });
  const doorPerformanceID = await doorPerformanceOption.getAttribute("value");
  if (!doorPerformanceID) throw new Error("No apareció la función para admitir boletos.");
  await door.locator("#door-performance").selectOption(doorPerformanceID);
  await expect(door.locator("#door-counter")).toHaveText("Entraron 0 de 2");
  await door.locator("#door-code").fill(folio);
  await door.locator("#door-code").press("Enter");
  await expect(door.locator("#door-tickets .door-ticket-card")).toHaveCount(2);
  await door.locator("#door-code").fill("AAAAAA");
  await door.locator("#door-code").press("Enter");
  await expect(door.locator("#door-result")).toHaveText("No encontramos ese boleto.");
  await expect(door.getByRole("button", { name: "Dejar pasar" })).toHaveCount(0);
  await door.locator("#door-code").fill(folio);
  await door.locator("#door-code").press("Enter");
  await expect(door.locator("#door-tickets .door-ticket-card")).toHaveCount(2);
  await door.getByRole("button", { name: "Dejar pasar" }).first().click();
  await expect(door.locator("#door-result")).toHaveText("Pasa: A1, Zona General");
  await expect(door.locator("#door-counter")).toHaveText("Entraron 1 de 2");
  await expect(door.locator("#door-tickets .door-ticket-card")).toHaveCount(2);
  await expect(door.getByRole("button", { name: "Dejar pasar" })).toHaveCount(1);
  await door.locator("#door-panel").screenshot({
    path: testInfo.outputPath("butaca-puerta-entrada.png"),
  });

  await door.getByRole("button", { name: "Dejar pasar" }).click();
  await expect(door.locator("#door-result")).toHaveText("Pasa: A2, Zona General");
  await expect(door.locator("#door-counter")).toHaveText("Entraron 2 de 2");

  const secondTicketCode = await customerTickets
    .locator(".ticket-card")
    .nth(1)
    .getAttribute("data-code");
  if (!secondTicketCode) throw new Error("El segundo boleto no tiene código.");
  await door.locator("#door-code").fill(secondTicketCode);
  await door.locator("#door-code").press("Enter");
  await expect(door.locator("#door-result")).toContainText(/Ya entró a las \d{2}:\d{2}/);
  await door.locator("#door-panel").screenshot({
    path: testInfo.outputPath("butaca-puerta-repetida.png"),
  });
  await expectFits(doorPage, "Funciones cercanas");

  const otherContext = await browser.newContext();
  const other = await otherContext.newPage();
  const otherCustomer = await openCustomerScreen(other, "butaca");
  const otherPerformance = otherCustomer
    .locator("article.function-card")
    .filter({ hasText: showTitle });
  await otherPerformance.getByRole("button", { name: "Elegir boletos" }).click();
  const occupied = otherCustomer.getByRole("button", { name: /Fila A, butaca A1/ });
  await expect(occupied).toBeDisabled();
  const occupiedScreenshot = testInfo.outputPath("butaca-mapa-ocupado.png");
  await otherCustomer.locator("#seat-selection").screenshot({ path: occupiedScreenshot });

  await expectFits(page, "Tus boletos");
  await expectFits(owner, "Tu cartelera");
  await ownerContext.close();
  await doorContext.close();
  await otherContext.close();
});

test("al editar una sala general prepara un mapa de cinco por ocho", async ({ browser }) => {
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");
  const hallName = `Cupo ${Date.now()}`;

  await panel.getByLabel("Nombre de la sala").fill(hallName);
  await panel.locator("#hall-type").selectOption("general");
  await panel.getByLabel("Lugares disponibles").fill("12");
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await expect(panel.getByRole("heading", { name: hallName })).toBeVisible();

  await panel
    .locator("#halls article.hall-card")
    .filter({ hasText: hallName })
    .getByRole("button", { name: "Editar" })
    .click();
  await panel.locator("#hall-type").selectOption("seated");
  await expect(panel.getByLabel("Filas")).toHaveValue("5");
  await expect(panel.getByLabel("Lugares por fila")).toHaveValue("8");
  await expect(panel.getByRole("button", { name: "Fila E, lugar 8, zona 1" })).toBeVisible();
  await expectFits(owner, "Tu cartelera");
  await ownerContext.close();
});

test("la taquilla cobra con descuento y registra la venta del QR", async ({
  browser,
}, testInfo) => {
  const stamp = String(Date.now());
  const hallName = `Sala equipo ${stamp}`;
  const showTitle = `Función equipo ${stamp}`;
  const discountName = `Estudiante ${stamp.slice(-6)}`;
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  const panel = await openMerchantScreen(owner, "butaca");

  await panel.getByLabel("Nombre de la sala").fill(hallName);
  await panel.getByLabel("Filas").fill("3");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("4");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await expect(panel.getByRole("heading", { name: hallName })).toBeVisible();

  await panel.locator("#discount-name").fill(discountName);
  await panel.locator("#discount-percent").fill("50");
  await panel.getByRole("button", { name: "Agregar descuento" }).click();
  await expect(panel.locator("#discounts")).toContainText(discountName);

  await panel.getByLabel("Título de la obra").fill(showTitle);
  await panel.getByRole("button", { name: "Agregar obra" }).click();
  await panel.locator("#performance-show").selectOption({ label: showTitle });
  await panel.locator("#performance-hall").selectOption({ label: hallName });
  await panel.getByLabel("Fecha y hora").fill(doorDateTime());
  await panel.getByLabel("General, en pesos").fill("100.00");
  await panel.getByRole("button", { name: "Crear función" }).click();
  const ownerPerformance = panel.locator("article.function-card").filter({ hasText: showTitle });
  await expect(ownerPerformance).toBeVisible();

  const teamContext = await browser.newContext();
  const cashier = await teamContext.newPage();
  let failedTeamSession = false;
  await cashier.route("**/api/team/session", async (route) => {
    if (failedTeamSession) {
      await route.continue();
      return;
    }
    failedTeamSession = true;
    await route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({ error: "No pudimos abrir la taquilla." }),
    });
  });
  let team = await openTeamScreen(cashier, "butaca");
  await expect(team.locator("#problem")).toContainText("No pudimos abrir la taquilla.");
  await expect(team.locator("#retry")).toBeVisible();
  let releaseSalesLoad!: () => void;
  const salesLoadGate = new Promise<void>((resolve) => {
    releaseSalesLoad = resolve;
  });
  let releaseDoorLoad!: () => void;
  const doorLoadGate = new Promise<void>((resolve) => {
    releaseDoorLoad = resolve;
  });
  let holdSalesLoad = true;
  await cashier.route("**/api/team/sales", async (route) => {
    if (holdSalesLoad) {
      holdSalesLoad = false;
      await salesLoadGate;
    }
    await route.continue();
  });
  let doorLoadCount = 0;
  await cashier.route("**/api/team/door/performances", async (route) => {
    doorLoadCount += 1;
    if (doorLoadCount > 1) {
      await route.continue();
      return;
    }
    await doorLoadGate;
    await route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({ error: "No pudimos cargar las funciones de puerta." }),
    });
  });
  const teamPerformance = team.locator("article.function-card").filter({ hasText: showTitle });
  try {
    await team.locator("#retry").click();
    await expect(team.locator("#today-sales")).toContainText("Cargando ventas…");
    await expect(teamPerformance).toHaveCount(0);
    releaseSalesLoad();
    await expect(teamPerformance).toBeVisible();
    await expect(team.locator("#door-counter")).toHaveText("Cargando funciones…");
    await team.locator("#door-tab").click();
  } finally {
    releaseSalesLoad();
    releaseDoorLoad();
  }
  await expect(team.locator("#today-sales")).not.toContainText("Cargando ventas…");
  await expect(team.locator("#door-counter")).toContainText(
    "No pudimos cargar las funciones de puerta.",
  );
  await expect(team.locator("#door-retry")).toBeVisible();
  await cashier.unroute("**/api/team/session");
  await cashier.unroute("**/api/team/sales");
  await team.locator("#door-retry").click();
  await expect(team.locator("#door-performance")).toContainText(showTitle);
  await cashier.unroute("**/api/team/door/performances");
  await team.locator("#sales-tab").click();
  await expect(teamPerformance).toBeVisible();
  await teamPerformance.getByRole("button", { name: "Vender boletos" }).click();
  await expect(team.getByRole("heading", { name: showTitle })).toBeVisible();
  await team.getByRole("button", { name: /Fila A, butaca A3/ }).click();
  await team.getByRole("button", { name: /Fila A, butaca A4/ }).click();
  await team
    .locator("#selected-list label")
    .filter({ hasText: "A3" })
    .locator("select")
    .selectOption({
      label: `${discountName} · 50%`,
    });
  await team.getByRole("button", { name: "Calcular total" }).click();
  await expect(team.locator("#quote-total")).toHaveText("Total: $150.00");
  await expect(team.locator("#quote-items")).toContainText(`A3 · $50.00 · ${discountName} 50%`);
  await expect(team.locator("#quote-items")).toContainText("A4 · $100.00");
  await team.getByRole("button", { name: "Cobrar" }).click();
  await expect(team.locator("#proposal-folio")).not.toBeEmpty();
  await expect(team.getByText(/Dile este folio a tu cliente/)).toBeVisible();
  const folio = (await team.locator("#proposal-folio").innerText()).trim();
  await team.locator("#proposal-confirmation").screenshot({
    path: testInfo.outputPath("butaca-taquilla-folio.png"),
  });

  await cashier.reload();
  const resumedTeam = cashier.frameLocator("iframe");
  await expect(resumedTeam.getByRole("heading", { name: "Funciones a la venta" })).toBeVisible();
  await expect(resumedTeam.getByText("Ventas de hoy en este QR")).toBeVisible();
  await expect(resumedTeam.getByText(`Folio ${folio}`)).toBeVisible();
  await resumedTeam.getByRole("button", { name: "Continuar al cobro" }).click();
  await payAsTeam(cashier);
  team = await openTeamScreen(cashier, "butaca");
  await team
    .locator("article.function-card")
    .filter({ hasText: showTitle })
    .getByRole("button", { name: "Vender boletos" })
    .click();
  await expect
    .poll(
      async () => {
        await team.getByRole("button", { name: "Actualizar" }).click();
        await expect(team.locator("#today-sales")).not.toContainText("Cargando ventas…");
        return team.locator("#today-sales").innerText();
      },
      { timeout: 30_000 },
    )
    .toContain("Pagado con SALE");
  await team.locator("#sales-section").screenshot({
    path: testInfo.outputPath("butaca-taquilla-ventas.png"),
  });
  await team.getByRole("button", { name: /Fila A, butaca A1/ }).click();
  await team
    .locator("#selected-list label")
    .filter({ hasText: "A1" })
    .locator("select")
    .selectOption({ label: `${discountName} · 50%` });
  await team.getByRole("button", { name: "Calcular total" }).click();
  await expect(team.locator("#quote-total")).toHaveText("Total: $50.00");
  const discountCard = panel.locator("#discounts article").filter({ hasText: discountName });
  await discountCard.getByRole("button", { name: "Desactivar" }).click();
  await expect(discountCard).toContainText("Inactivo");
  await team.getByRole("button", { name: "Calcular total" }).click();
  await expect(team.locator("#active-discounts")).not.toContainText(discountName);
  await expect(team.locator("#quote-preview")).toBeHidden();
  await team.getByRole("button", { name: "Calcular total" }).click();
  await expect(team.locator("#quote-total")).toHaveText("Total: $100.00");

  const fitContext = await browser.newContext();
  const fitPage = await fitContext.newPage();
  await openTeamScreen(fitPage, "butaca");
  await expectFits(fitPage, "Funciones a la venta");

  const customerContext = await browser.newContext();
  const customerPage = await customerContext.newPage();
  const customer = await openCustomerScreen(customerPage, "butaca");
  const publicPerformance = customer
    .locator("article.function-card")
    .filter({ hasText: showTitle });
  await publicPerformance.getByRole("button", { name: "Elegir boletos" }).click();
  await expect(customer.getByRole("button", { name: /Fila A, butaca A3/ })).toBeDisabled();
  await expect(customer.getByRole("button", { name: /Fila A, butaca A4/ })).toBeDisabled();
  await customer.locator("#seat-selection").screenshot({
    path: testInfo.outputPath("butaca-mapa-taquilla-ocupado.png"),
  });

  await ownerPerformance.getByRole("button", { name: "Ver vendidos" }).click();
  await expect(panel.locator("#sold-count")).toHaveText("2 boletos vendidos");
  await expect(panel.locator("#paid-sales")).toHaveText("2 boletos · $150.00");
  await expect(panel.locator("#outside-sales")).toHaveText("0 boletos · $0.00");
  await expect(panel.locator("#sold-tickets")).toContainText(`Descuento ${discountName} 50%`);

  await ownerContext.close();
  await teamContext.close();
  await fitContext.close();
  await customerContext.close();
});

test("la taquilla vacía ofrece cobrar de otra forma", async ({ page }) => {
  await page.route("**/api/team/performances", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ performances: [] }),
    }),
  );
  await page.route("**/api/team/sales", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ sales: [], more: false }),
    }),
  );
  await page.route("**/api/team/door/performances", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ performances: [] }),
    }),
  );

  const team = await openTeamScreen(page, "butaca");
  await expect(team.locator("#empty-state")).toHaveText(
    "No hay funciones a la venta. Agrégalas en el panel de Butaca.",
  );
  await expect(page.getByText("Armar la cuenta de otra forma")).toBeVisible({
    timeout: 12_000,
  });
});
