// Las capturas del README: corre make capturas. Siembra datos de demostración y toma solo el marco de cada pantalla.
import { type BrowserContext, expect, type Page, test } from "@playwright/test";
import { openCustomerScreen, openMerchantScreen, openTeamScreen, pay, payAsTeam } from "./sale";

function startsAt(hours: number) {
  const date = new Date(Date.now() + hours * 60 * 60 * 1000);
  const part = (value: number) => String(value).padStart(2, "0");
  return `${date.getUTCFullYear()}-${part(date.getUTCMonth() + 1)}-${part(date.getUTCDate())}T${part(date.getUTCHours())}:${part(date.getUTCMinutes())}`;
}

function uniqueName(base: string, existing: string[]) {
  if (!existing.includes(base)) return base;
  for (let suffix = 2; ; suffix++) {
    const candidate = `${base} (${suffix})`;
    if (!existing.includes(candidate)) return candidate;
  }
}

function hallLabel(name: string) {
  const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return new RegExp(`${escaped} ·`);
}

async function createHall(panel: ReturnType<Page["frameLocator"]>, name: string) {
  await panel.locator("#hall-name").fill(name);
  await panel.getByLabel("Filas").fill("3");
  await panel.getByLabel("Filas").press("Tab");
  await panel.getByLabel("Lugares por fila").fill("4");
  await panel.getByLabel("Lugares por fila").press("Tab");
  await expect(panel.locator("#hall-type")).toHaveValue("seated");
  await panel.getByRole("button", { name: "Guardar sala" }).click();
  await expect
    .poll(async () =>
      (await panel.locator("#halls .hall-card h3").allTextContents()).some((text) => text === name),
    )
    .toBe(true);
}

async function ensureShow(panel: ReturnType<Page["frameLocator"]>, title: string) {
  const titles = await panel.locator("#shows .show-card").allTextContents();
  if (!titles.includes(title)) {
    await panel.locator("#show-title").fill(title);
    await panel.getByRole("button", { name: "Agregar obra" }).click();
  }
  await expect
    .poll(async () =>
      (await panel.locator("#shows .show-card").allTextContents()).some((text) => text === title),
    )
    .toBe(true);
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
  await panel.getByLabel("General, en pesos").fill("100.00");
  await panel.getByRole("button", { name: "Crear función" }).click();
  const performance = panel
    .locator("#performances article.function-card")
    .filter({ hasText: title })
    .filter({ hasText: hallLabel(hall) });
  await expect(performance.getByRole("button", { name: "Ver vendidos" })).toBeVisible();
  return performance;
}

async function createDemoDiscount(panel: ReturnType<Page["frameLocator"]>) {
  const cards = panel.locator("#discounts article");
  const names = await cards.locator("h3").allTextContents();
  const discountName = uniqueName("Estudiante 50%", names);
  const count = await cards.count();
  for (let index = 0; index < count; index++) {
    const card = panel.locator("#discounts article").nth(index);
    const deactivate = card.getByRole("button", { name: "Desactivar", exact: true });
    if ((await deactivate.count()) === 0) continue;
    await deactivate.click();
    await expect(card.locator("p")).toContainText("Inactivo");
  }
  await panel.locator("#discount-name").fill(discountName);
  await panel.locator("#discount-percent").fill("50");
  await panel.getByRole("button", { name: "Agregar descuento", exact: true }).click();
  const created = panel.locator("#discounts article").filter({ hasText: discountName });
  await expect(created.locator("p")).toHaveText("50% · Activo");
  return discountName;
}

async function restorePointShow(owner: Page, showID: string) {
  await owner.reload();
  const panel = owner.frameLocator("iframe");
  await expect(panel.locator("#time-zone")).toContainText("Ciudad de México");
  const point = panel.locator("#panel-points article").first();
  const update = owner.waitForResponse(
    (response) =>
      response.url().includes("/api/panel/points/") &&
      response.url().endsWith("/show") &&
      response.request().method() === "PUT",
  );
  await point.locator("select").selectOption(showID);
  expect((await update).ok()).toBeTruthy();
  await expect(point.locator("select")).toHaveValue(showID);
}

test("genera las capturas del README con datos de demostración", async ({ browser }) => {
  const contexts: BrowserContext[] = [];
  let qrRestore: { owner: Page; showID: string } | undefined;
  try {
    const ownerContext = await browser.newContext();
    contexts.push(ownerContext);
    const owner = await ownerContext.newPage();
    const panelData = owner.waitForResponse(
      (response) => response.url().endsWith("/api/panel") && response.request().method() === "GET",
    );
    const panel = await openMerchantScreen(owner, "butaca");
    expect((await panelData).ok()).toBeTruthy();
    await expect(panel.locator("#time-zone")).toContainText("Ciudad de México");

    const hallNames = await panel.locator("#halls .hall-card h3").allTextContents();
    const hallName = uniqueName("Sala Principal", hallNames);
    await createHall(panel, hallName);
    await ensureShow(panel, "La casa de Bernarda Alba");
    await ensureShow(panel, "Pastorela 2026");
    const discountName = await createDemoDiscount(panel);
    await createPerformance(panel, "La casa de Bernarda Alba", hallName, 2);
    await createPerformance(panel, "Pastorela 2026", hallName, 3);

    const cashierContext = await browser.newContext();
    contexts.push(cashierContext);
    const cashier = await cashierContext.newPage();
    let team = await openTeamScreen(cashier, "butaca");
    await owner.reload();
    const member = panel.locator("#team-members article").first();
    await expect(member).toBeVisible();
    await member.locator("input").fill("Lupita, taquilla");
    await member.getByRole("button", { name: "Guardar nombre" }).click();
    await expect(member.locator("h3")).toHaveText("Lupita, taquilla");

    const point = panel.locator("#panel-points article").first();
    await expect(point).toBeVisible();
    const pointShow = point.locator("select");
    const previousShowID = await pointShow.inputValue();
    const demoShowID = await pointShow
      .locator("option")
      .filter({ hasText: /^La casa de Bernarda Alba$/ })
      .getAttribute("value");
    if (!demoShowID) throw new Error("No se encontró la obra de demostración para ligar el QR.");
    if (previousShowID !== demoShowID) {
      qrRestore = { owner, showID: previousShowID };
      const linkRequest = owner.waitForResponse(
        (response) =>
          response.url().includes("/api/panel/points/") &&
          response.url().endsWith("/show") &&
          response.request().method() === "PUT",
      );
      await pointShow.selectOption(demoShowID);
      expect((await linkRequest).ok()).toBeTruthy();
    }

    const customerContext = await browser.newContext();
    contexts.push(customerContext);
    const customerPage = await customerContext.newPage();
    const customer = await openCustomerScreen(customerPage, "butaca");
    const customerPerformance = customer
      .locator("article.function-card")
      .filter({ hasText: "La casa de Bernarda Alba" })
      .filter({ hasText: hallLabel(hallName) });
    await customerPerformance.getByRole("button", { name: "Elegir boletos" }).click();
    await expect(customer.locator("#seat-selection")).toBeVisible();
    await expect(customer.getByRole("button", { name: /Fila A, butaca A1/ })).toBeVisible();
    await customer.locator("#seat-selection").screenshot({
      path: "../docs/capturas/publico-mapa.png",
    });
    await customer.getByRole("button", { name: /Fila A, butaca A1/ }).click();
    await customer.getByRole("button", { name: "Seguir con $100.00" }).click();
    await pay(customerPage);

    const teamPerformance = team
      .locator("#performance-list article.function-card")
      .filter({ hasText: "La casa de Bernarda Alba" })
      .filter({ hasText: hallName });
    await teamPerformance.getByRole("button", { name: "Vender boletos" }).click();
    await team.getByRole("button", { name: /Fila A, butaca A2/ }).click();
    await team.getByRole("button", { name: /Fila A, butaca A3/ }).click();
    const discountLabel = `${discountName} · 50%`;
    await team.locator("#selected-list label select").nth(0).selectOption({ label: discountLabel });
    await team.locator("#selected-list label select").nth(1).selectOption({ label: discountLabel });
    await team.getByRole("button", { name: "Calcular total" }).click();
    await expect(team.locator("#quote-items")).toContainText(`${discountName} 50%`);
    await expect(team.locator("#quote-total")).toHaveText("Total: $100.00");
    const viewport = cashier.viewportSize();
    if (!viewport) throw new Error("No se pudo ajustar el encuadre de taquilla.");
    await cashier.setViewportSize({ ...viewport, height: 1600 });
    await team.locator("#sale-section").screenshot({
      path: "../docs/capturas/taquilla.png",
    });

    await team.getByRole("button", { name: "Cobrar" }).click();
    await expect(team.locator("#proposal-confirmation")).toBeVisible();
    const folio = (await team.locator("#proposal-folio").innerText()).trim();
    await team.getByRole("button", { name: "Continuar al cobro" }).click();
    await payAsTeam(cashier);

    team = await openTeamScreen(cashier, "butaca");
    await team.getByRole("tab", { name: "Puerta" }).click();
    const doorOption = team
      .locator("#door-performance option")
      .filter({ hasText: "La casa de Bernarda Alba" })
      .filter({ hasText: hallLabel(hallName) });
    await expect(doorOption).toHaveCount(1);
    const performanceID = await doorOption.getAttribute("value");
    if (!performanceID) throw new Error("No apareció la función para registrar la entrada.");
    await team.locator("#door-performance").selectOption(performanceID);
    await expect(team.locator("#door-counter")).toHaveText("Entraron 0 de 3");
    await team.locator("#door-code").fill(folio);
    await team.locator("#door-code").press("Enter");
    await expect(team.locator("#door-tickets .door-ticket-card")).toHaveCount(2);
    await team.getByRole("button", { name: "Dejar pasar" }).first().click();
    await expect(team.locator("#door-result")).toHaveText(/^Pasa:/);
    await expect(team.locator("#door-counter")).toHaveText("Entraron 1 de 3");
    await team.locator("#door-panel").screenshot({ path: "../docs/capturas/puerta.png" });

    await owner.reload();
    const ownerPerformance = panel
      .locator("#performances article.function-card")
      .filter({ hasText: "La casa de Bernarda Alba" })
      .filter({ hasText: hallLabel(hallName) });
    await ownerPerformance.getByRole("button", { name: "Ver vendidos" }).click();
    await expect(panel.locator("#admission-count")).toHaveText("Entraron 1 de 3");
    await expect(panel.locator("#sales-by-point")).toContainText("boletos");
    await expect(panel.locator("#sales-by-member")).toContainText("Lupita, taquilla");
    await expect(panel.locator("#sales-by-member")).toContainText("Vendió 2");
    await expect(panel.locator("#sales-by-member")).toContainText("Dejó pasar 1");
    await expect(panel.locator("#sales-by-discount")).toContainText(`${discountName} 50%`);
    await panel.locator("#report-summary").screenshot({
      path: "../docs/capturas/panel-reporte.png",
    });
  } finally {
    try {
      if (qrRestore) await restorePointShow(qrRestore.owner, qrRestore.showID);
    } finally {
      await Promise.all(contexts.map((context) => context.close()));
    }
  }
});
