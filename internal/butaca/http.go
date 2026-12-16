package butaca

import (
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"modulo/kit/sale"
)

//go:embed screens
var files embed.FS

var pages = template.Must(template.ParseFS(files, "screens/*.html"))

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.showCustomer)
	mux.HandleFunc("GET /panel", s.showPanel)
	mux.HandleFunc("GET /team", s.showTeam)
	mux.HandleFunc("GET /api/customer/session", s.sale.AsCustomer(s.log, s.customerSession))
	mux.HandleFunc("POST /api/orders", s.sale.AsCustomer(s.log, s.createOrder))
	mux.HandleFunc("POST /api/my-orders", s.sale.AsCustomer(s.log, s.handleMyOrders))
	mux.HandleFunc("GET /api/public/performances", s.handlePublicPerformances)
	mux.HandleFunc("GET /api/public/performances/{id}", s.publicMap)
	mux.HandleFunc("GET /api/team/session", s.sale.AsTeam(s.log, s.teamSession))
	mux.HandleFunc("GET /api/team/performances", s.sale.AsTeam(s.log, s.handleTeamPerformances))
	mux.HandleFunc("GET /api/team/performances/{id}", s.sale.AsTeam(s.log, s.teamMap))
	mux.HandleFunc("GET /api/team/discounts", s.sale.AsTeam(s.log, s.handleTeamDiscounts))
	mux.HandleFunc("POST /api/team/quote", s.sale.AsTeam(s.log, s.handleTeamQuote))
	mux.HandleFunc("POST /api/team/orders", s.sale.AsTeam(s.log, s.handleTeamOrder))
	mux.HandleFunc("GET /api/team/sales", s.sale.AsTeam(s.log, s.handleTeamSales))
	mux.HandleFunc("GET /api/team/door/performances", s.sale.AsTeam(s.log, s.handleDoorPerformances))
	mux.HandleFunc("POST /api/team/door/check", s.sale.AsTeam(s.log, s.handleDoorCheck))
	mux.HandleFunc("GET /api/panel", s.sale.AsMerchant(s.log, s.handlePanelData))
	mux.HandleFunc("POST /api/panel/settings", s.sale.AsMerchant(s.log, s.saveTimeZone))
	mux.HandleFunc("POST /api/panel/discounts", s.sale.AsMerchant(s.log, s.createDiscount))
	mux.HandleFunc("PUT /api/panel/discounts/{id}", s.sale.AsMerchant(s.log, s.updateDiscount))
	mux.HandleFunc("PATCH /api/panel/discounts/{id}/active", s.sale.AsMerchant(s.log, s.handleSetDiscountActive))
	mux.HandleFunc("POST /api/panel/halls", s.sale.AsMerchant(s.log, s.createHall))
	mux.HandleFunc("PUT /api/panel/halls/{id}", s.sale.AsMerchant(s.log, s.updateHall))
	mux.HandleFunc("POST /api/panel/halls/{id}/duplicate", s.sale.AsMerchant(s.log, s.copyHall))
	mux.HandleFunc("POST /api/panel/shows", s.sale.AsMerchant(s.log, s.createShow))
	mux.HandleFunc("POST /api/panel/performances", s.sale.AsMerchant(s.log, s.createPerformance))
	mux.HandleFunc("GET /api/panel/performances/{id}", s.sale.AsMerchant(s.log, s.handlePerformanceSales))
	mux.HandleFunc("GET /api/panel/performances/{id}/map", s.sale.AsMerchant(s.log, s.handlePanelPerformanceMap))
	mux.HandleFunc("POST /api/panel/performances/{id}/cancel", s.sale.AsMerchant(s.log, s.handleCancelPerformance))
	mux.HandleFunc("POST /api/panel/orders/{id}/refunded", s.sale.AsMerchant(s.log, s.handleMarkRefunded))
	mux.HandleFunc("POST /api/panel/orders/{id}/refund-request", s.sale.AsMerchant(s.log, s.handleRefundRequest))
	mux.HandleFunc("POST /api/panel/tickets/{id}/seat", s.sale.AsMerchant(s.log, s.handleReassignTicket))
	mux.HandleFunc("PUT /api/panel/team/{key}", s.sale.AsMerchant(s.log, s.handleSetTeamMemberName))
	mux.HandleFunc("PUT /api/panel/points/{point_id}/show", s.sale.AsMerchant(s.log, s.handleSetPointShow))
	mux.HandleFunc("GET /{file}", s.asset)
	mux.HandleFunc("GET /vendor/{file}", s.vendorAsset)
}

func (s *Service) showCustomer(w http.ResponseWriter, _ *http.Request) {
	sale.Render(w, s.log, pages, "customer.html", s.origins.Customer, nil)
}

func (s *Service) showPanel(w http.ResponseWriter, _ *http.Request) {
	sale.Render(w, s.log, pages, "panel.html", s.origins.Merchant, nil)
}

func (s *Service) showTeam(w http.ResponseWriter, _ *http.Request) {
	sale.Render(w, s.log, pages, "team.html", s.origins.Team, nil)
}

func (s *Service) customerSession(w http.ResponseWriter, r *http.Request, customer sale.Customer) {
	if err := s.rememberPoint(r, customer.InstallID, customer.Point); err != nil {
		s.fail(w, "guardar el QR", err)
		return
	}
	timeZone, err := s.timeZone(r.Context(), customer.InstallID)
	if err != nil {
		s.fail(w, "abrir la cartelera", err)
		return
	}
	reply := map[string]any{"time_zone": timeZone}
	if customer.Point.ID != uuid.Nil {
		show, err := s.customerShow(r.Context(), customer.InstallID, customer.Point.ID)
		if err != nil {
			s.fail(w, "abrir la cartelera", err)
			return
		}
		if show != nil {
			reply["show_id"] = *show
		}
	}
	sale.Reply(w, http.StatusOK, reply)
}

func (s *Service) teamSession(w http.ResponseWriter, r *http.Request, team sale.Team) {
	if team.InstallID == uuid.Nil || team.Point.ID == uuid.Nil || team.Member.ID == "" {
		s.replyInputError(w, ErrInvalidSelection)
		return
	}
	seen := time.Now()
	if err := pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error {
		if err := savePoint(r.Context(), tx, team.InstallID, team.Point, seen); err != nil {
			return err
		}
		return saveTeamMember(r.Context(), tx, team.InstallID, team.Member.ID, seen)
	}); err != nil {
		s.fail(w, "abrir la taquilla", err)
		return
	}
	timeZone, err := s.timeZone(r.Context(), team.InstallID)
	if err != nil {
		s.fail(w, "abrir la taquilla", err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]string{"point_name": team.Point.Name, "time_zone": timeZone})
}

func (s *Service) rememberPoint(r *http.Request, install uuid.UUID, point sale.Point) error {
	if point.ID == uuid.Nil {
		return nil
	}
	return pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error {
		return savePoint(r.Context(), tx, install, point, time.Now())
	})
}

func (s *Service) handleTeamPerformances(w http.ResponseWriter, r *http.Request, team sale.Team) {
	performances, err := s.teamPerformances(r.Context(), team.InstallID)
	if err != nil {
		s.fail(w, "leer las funciones de taquilla", err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"performances": performances})
}

func (s *Service) teamMap(w http.ResponseWriter, r *http.Request, team sale.Team) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "La función no es válida.")
		return
	}
	view, err := s.teamPerformanceMap(r.Context(), team.InstallID, id)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, view)
}

func (s *Service) handleTeamDiscounts(w http.ResponseWriter, r *http.Request, team sale.Team) {
	discounts, err := s.teamDiscounts(r.Context(), team.InstallID)
	if err != nil {
		s.fail(w, "leer los descuentos de taquilla", err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"discounts": discounts})
}

func (s *Service) handleTeamQuote(w http.ResponseWriter, r *http.Request, team sale.Team) {
	var input TeamOrderInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	quote, err := s.quoteTeam(r.Context(), team, input)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, quote)
}

func (s *Service) handleTeamOrder(w http.ResponseWriter, r *http.Request, team sale.Team) {
	var input TeamOrderInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	reply, err := s.ProposeTeam(r.Context(), team, sale.Pass(r), input)
	if err != nil {
		s.replyProposalError(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, reply)
}

func (s *Service) handleTeamSales(w http.ResponseWriter, r *http.Request, team sale.Team) {
	sales, err := s.teamSales(r.Context(), team.InstallID, team.Point.ID)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, sales)
}

func (s *Service) handlePanelData(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	data, err := s.panelData(r.Context(), merchant.InstallID)
	if err != nil {
		s.fail(w, "leer el panel", err)
		return
	}
	sale.Reply(w, http.StatusOK, data)
}

func (s *Service) saveTimeZone(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var input struct {
		TimeZone string `json:"time_zone"`
	}
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	if err := s.setTimeZone(r.Context(), merchant.InstallID, input.TimeZone); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) createDiscount(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var input DiscountInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	id, err := s.saveDiscount(r.Context(), merchant.InstallID, input, uuid.Nil)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": id})
}

func (s *Service) updateDiscount(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "El descuento no es válido.")
		return
	}
	var input DiscountInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	if _, err := s.saveDiscount(r.Context(), merchant.InstallID, input, id); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleSetDiscountActive(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "El descuento no es válido.")
		return
	}
	var input struct {
		Active bool `json:"active"`
	}
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	if err := s.setDiscountActive(r.Context(), merchant.InstallID, id, input.Active); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) createHall(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var input HallInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	id, err := s.saveHall(r.Context(), merchant.InstallID, input, uuid.Nil)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": id})
}

func (s *Service) updateHall(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "La sala no es válida.")
		return
	}
	var input HallInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	if _, err := s.saveHall(r.Context(), merchant.InstallID, input, id); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) copyHall(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "La sala no es válida.")
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	copyID, err := s.duplicateHall(r.Context(), merchant.InstallID, id, input.Name)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": copyID})
}

func (s *Service) createShow(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var input ShowInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	id, err := s.addShow(r.Context(), merchant.InstallID, input)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": id})
}

func (s *Service) createPerformance(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var input PerformanceInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	id, err := s.addPerformance(r.Context(), merchant.InstallID, input)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": id})
}

func (s *Service) handlePerformanceSales(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "La función no es válida.")
		return
	}
	result, err := s.performanceSales(r.Context(), merchant.InstallID, id)
	if err != nil {
		s.fail(w, "leer las ventas", err)
		return
	}
	sale.Reply(w, http.StatusOK, result)
}

func (s *Service) handleCancelPerformance(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "La función no es válida.")
		return
	}
	if err := s.cancelPerformance(r.Context(), merchant.InstallID, id); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Service) handlePanelPerformanceMap(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "La función no es válida.")
		return
	}
	view, err := s.panelPerformanceMap(r.Context(), merchant.InstallID, id)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, view)
}

func (s *Service) handleMarkRefunded(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "El pedido no es válido.")
		return
	}
	if err := s.markRefunded(r.Context(), merchant.InstallID, id); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleRefundRequest(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "El pedido no es válido.")
		return
	}
	if err := s.requestRefund(r.Context(), merchant.InstallID, id); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleReassignTicket(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "El boleto no es válido.")
		return
	}
	var input struct {
		SeatID uuid.UUID `json:"seat_id"`
	}
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	if err := s.reassignTicket(r.Context(), merchant.InstallID, id, input.SeatID); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleSetTeamMemberName(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var input struct {
		Name string `json:"name"`
	}
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	if err := s.setTeamMemberName(r.Context(), merchant.InstallID, r.PathValue("key"), input.Name); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleSetPointShow(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	point, err := uuid.Parse(r.PathValue("point_id"))
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "El QR no es válido.")
		return
	}
	var input map[string]json.RawMessage
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	rawShow, ok := input["show_id"]
	if !ok {
		s.replyInputError(w, ErrInvalidSelection)
		return
	}
	var show *uuid.UUID
	if string(rawShow) != "null" {
		var parsed uuid.UUID
		if err := json.Unmarshal(rawShow, &parsed); err != nil || parsed == uuid.Nil {
			s.replyInputError(w, ErrInvalidSelection)
			return
		}
		show = &parsed
	}
	if err := s.setPointShow(r.Context(), merchant.InstallID, point, show); err != nil {
		s.replyInputError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handlePublicPerformances(w http.ResponseWriter, r *http.Request) {
	install, err := sale.InstallID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos el comercio.")
		return
	}
	performances, err := s.publicPerformances(r.Context(), install)
	if err != nil {
		s.fail(w, "leer funciones públicas", err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"performances": performances})
}

func (s *Service) publicMap(w http.ResponseWriter, r *http.Request) {
	install, err := sale.InstallID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos el comercio.")
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusNotFound, "No encontramos esa función.")
		return
	}
	view, err := s.performanceMap(r.Context(), install, id)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, view)
}

func (s *Service) createOrder(w http.ResponseWriter, r *http.Request, customer sale.Customer) {
	var input PurchaseInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	reply, err := s.Propose(r.Context(), customer, sale.Pass(r), input)
	if err != nil {
		s.replyProposalError(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, reply)
}

func (s *Service) handleMyOrders(w http.ResponseWriter, r *http.Request, customer sale.Customer) {
	var input MyOrdersInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	orders, err := s.myOrders(r.Context(), customer.InstallID, input.Tokens)
	if err != nil {
		s.replyInputError(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"orders": orders})
}

func (s *Service) asset(w http.ResponseWriter, r *http.Request) {
	switch r.PathValue("file") {
	case "butaca.css", "customer.js", "panel.js", "team.js", "scanner.js":
		http.ServeFileFS(w, r, files, "screens/"+r.PathValue("file"))
	default:
		http.NotFound(w, r)
	}
}

func (s *Service) vendorAsset(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("file") != "zxing-0.21.3.min.js" {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, files, "screens/vendor/"+r.PathValue("file"))
}

func parsePathID(r *http.Request) (uuid.UUID, error) {
	return uuid.Parse(r.PathValue("id"))
}

func (s *Service) replyInputError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidHall), errors.Is(err, ErrInvalidName), errors.Is(err, ErrInvalidPrice),
		errors.Is(err, ErrInvalidDiscount), errors.Is(err, ErrInvalidSelection), errors.Is(err, ErrTooManyTickets),
		errors.Is(err, ErrTooManyTeamTickets), errors.Is(err, ErrTooManyOrders), errors.Is(err, ErrTotalTooHigh),
		errors.Is(err, ErrInvalidTimeZone):
		sale.ReplyError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSeatUnavailable), errors.Is(err, ErrSeatOccupied),
		errors.Is(err, ErrTicketNotReassignable), errors.Is(err, ErrRefundUnavailable),
		errors.Is(err, ErrHallSold), errors.Is(err, ErrHallBusy), errors.Is(err, ErrPerformanceClosed):
		message := err.Error()
		if errors.Is(err, ErrSeatUnavailable) {
			message += ". Actualiza el mapa."
		}
		sale.ReplyError(w, http.StatusConflict, message)
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrDiscountNotFound):
		sale.ReplyError(w, http.StatusNotFound, err.Error())
	default:
		s.fail(w, "procesar la solicitud", err)
	}
}

func (s *Service) replyProposalError(w http.ResponseWriter, err error) {
	var rejected *sale.RejectedError
	switch {
	case errors.Is(err, ErrSeatUnavailable):
		sale.ReplyError(w, http.StatusConflict, "Alguien ganó esa butaca. Actualiza el mapa.")
	case errors.Is(err, ErrInvalidSelection):
		sale.ReplyError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrTooManyTickets), errors.Is(err, ErrTooManyTeamTickets):
		sale.ReplyError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrInvalidPrice), errors.Is(err, ErrInvalidHall), errors.Is(err, ErrInvalidName):
		sale.ReplyError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrTotalTooHigh):
		sale.ReplyError(w, http.StatusBadRequest, "El total no puede pasar de $50,000.00.")
	case errors.Is(err, ErrTeamQuoteChanged):
		sale.ReplyError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrPerformanceClosed):
		sale.ReplyError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNotFound):
		sale.ReplyError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &rejected):
		sale.ReplyError(w, http.StatusConflict, rejected.Message)
	case errors.Is(err, sale.ErrWrongScreen):
		s.log.Error("propuesta en una pantalla incorrecta", "error", err)
		sale.ReplyError(w, http.StatusInternalServerError, "Esta pantalla tiene un error. Avísale al comercio.")
	default:
		s.fail(w, "preparar la compra", err)
	}
}

func (s *Service) fail(w http.ResponseWriter, action string, err error) {
	s.log.Error(action, "error", err)
	sale.ReplyError(w, http.StatusInternalServerError, "Algo falló. Intenta otra vez.")
}
