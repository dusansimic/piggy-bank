package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
	"github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1/piggybankv1connect"
	"github.com/dusansimic/piggy-bank/backend/internal/money"
	"github.com/dusansimic/piggy-bank/backend/internal/period"
)

const (
	accountNameKey  = "accounts_user_id_name_key"
	envelopeNameKey = "envelopes_account_id_name_key"
	defaultColor    = "slate"
)

// AccountService implements piggybankv1connect.AccountServiceHandler.
type AccountService struct {
	piggybankv1connect.UnimplementedAccountServiceHandler

	store *db.Store
	clock Clock
}

// NewAccountService returns the AccountService.
func NewAccountService(store *db.Store, clock Clock) *AccountService {
	return &AccountService{store: store, clock: clock}
}

var accountKindToDB = map[piggybankv1.AccountKind]sqlc.AccountKind{
	piggybankv1.AccountKind_ACCOUNT_KIND_CASH:       sqlc.AccountKindCash,
	piggybankv1.AccountKind_ACCOUNT_KIND_DEBIT:      sqlc.AccountKindDebit,
	piggybankv1.AccountKind_ACCOUNT_KIND_SAVINGS:    sqlc.AccountKindSavings,
	piggybankv1.AccountKind_ACCOUNT_KIND_INVESTMENT: sqlc.AccountKindInvestment,
}

func accountKindFromDB(k sqlc.AccountKind) piggybankv1.AccountKind {
	for p, d := range accountKindToDB {
		if d == k {
			return p
		}
	}
	return piggybankv1.AccountKind_ACCOUNT_KIND_UNSPECIFIED
}

func parseAccountKind(field string, k piggybankv1.AccountKind) (sqlc.AccountKind, error) {
	d, ok := accountKindToDB[k]
	if !ok {
		return "", InvalidArgument(field, "must be set to a valid account kind")
	}
	return d, nil
}

func envelopeToProto(r sqlc.ListEnvelopeBalancesRow, currency string) *piggybankv1.Envelope {
	return &piggybankv1.Envelope{
		Id: r.ID.String(), AccountId: r.AccountID.String(), Name: r.Name, Color: r.Color,
		SortOrder: r.SortOrder, Archived: r.ArchivedAt.Valid,
		Balance: &piggybankv1.Money{AmountMinor: r.BalanceMinor, CurrencyCode: currency},
	}
}

func accountToProto(a sqlc.Account, balance int64, envs []*piggybankv1.Envelope) *piggybankv1.Account {
	return &piggybankv1.Account{
		Id: a.ID.String(), Name: a.Name, Kind: accountKindFromDB(a.Kind), CurrencyCode: a.CurrencyCode,
		SortOrder: a.SortOrder, Archived: a.ArchivedAt.Valid,
		Balance:   &piggybankv1.Money{AmountMinor: balance, CurrencyCode: a.CurrencyCode},
		Envelopes: envs, CreatedAt: timestamppb.New(a.CreatedAt),
	}
}

// loadAccountView builds the API view of one account with envelopes and balances.
func loadAccountView(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, a sqlc.Account, includeArchivedEnvelopes bool) (*piggybankv1.Account, error) {
	rows, err := q.ListEnvelopeBalances(ctx, sqlc.ListEnvelopeBalancesParams{
		UserID: userID, AccountID: uuid.NullUUID{UUID: a.ID, Valid: true}, IncludeArchived: true,
	})
	if err != nil {
		return nil, fmt.Errorf("read envelope balances: %w", err)
	}
	var total int64
	envs := make([]*piggybankv1.Envelope, 0, len(rows))
	for _, r := range rows {
		total += r.BalanceMinor
		if r.ArchivedAt.Valid && !includeArchivedEnvelopes {
			continue
		}
		envs = append(envs, envelopeToProto(r, a.CurrencyCode))
	}
	return accountToProto(a, total, envs), nil
}

// ListAccounts returns the accounts with envelopes and balances. One query for accounts and
// one for all envelope balances (the account balance is the sum of its envelope balances).
func (s *AccountService) ListAccounts(ctx context.Context, req *piggybankv1.ListAccountsRequest) (*piggybankv1.ListAccountsResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	res := &piggybankv1.ListAccountsResponse{Accounts: []*piggybankv1.Account{}}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		accounts, err := q.ListAccounts(ctx, sqlc.ListAccountsParams{UserID: user.ID, IncludeArchived: req.GetIncludeArchived()})
		if err != nil {
			return err
		}
		rows, err := q.ListEnvelopeBalances(ctx, sqlc.ListEnvelopeBalancesParams{UserID: user.ID, IncludeArchived: true})
		if err != nil {
			return err
		}
		byAccount := make(map[uuid.UUID][]sqlc.ListEnvelopeBalancesRow)
		for _, r := range rows {
			byAccount[r.AccountID] = append(byAccount[r.AccountID], r)
		}
		for _, a := range accounts {
			var total int64
			envs := []*piggybankv1.Envelope{}
			for _, r := range byAccount[a.ID] {
				total += r.BalanceMinor
				if r.ArchivedAt.Valid && !req.GetIncludeArchived() {
					continue
				}
				envs = append(envs, envelopeToProto(r, a.CurrencyCode))
			}
			res.Accounts = append(res.Accounts, accountToProto(a, total, envs))
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

// GetAccount returns one account with its envelopes (archived envelopes included).
func (s *AccountService) GetAccount(ctx context.Context, req *piggybankv1.GetAccountRequest) (*piggybankv1.GetAccountResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	var view *piggybankv1.Account
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		a, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		}
		if err != nil {
			return err
		}
		view, err = loadAccountView(ctx, q, user.ID, a, true)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.GetAccountResponse{Account: view}, nil
}

// CreateAccount creates an account, optional envelopes and an optional opening deposit in one
// transaction. Opening items point to the envelopes by index.
func (s *AccountService) CreateAccount(ctx context.Context, req *piggybankv1.CreateAccountRequest) (*piggybankv1.CreateAccountResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	name, err := requireText("name", req.GetName(), maxNameLen)
	if err != nil {
		return nil, err
	}
	kind, err := parseAccountKind("kind", req.GetKind())
	if err != nil {
		return nil, err
	}
	names, err := validateEnvelopeNames(req.GetEnvelopeNames())
	if err != nil {
		return nil, err
	}
	today := userToday(user, s.clock)
	openingOn, err := dateOrDefault("opening_on", req.GetOpeningOn(), today)
	if err != nil {
		return nil, err
	}
	if err := checkOpeningBalance(req, len(names)); err != nil {
		return nil, err
	}

	var view *piggybankv1.Account
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		cur, err := q.GetCurrency(ctx, strings.ToUpper(strings.TrimSpace(req.GetCurrencyCode())))
		if errors.Is(err, pgx.ErrNoRows) {
			return InvalidArgument("currency_code", "unknown currency")
		}
		if err != nil {
			return err
		}
		existing, err := q.ListAccounts(ctx, sqlc.ListAccountsParams{UserID: user.ID, IncludeArchived: true})
		if err != nil {
			return err
		}
		accID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		acc, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
			ID: accID, UserID: user.ID, Name: name, Kind: kind, CurrencyCode: cur.Code, SortOrder: int32(len(existing)), //nolint:gosec // small
		})
		if isUniqueViolation(err, accountNameKey) {
			return InvalidArgument("name", "an account with this name already exists")
		}
		if err != nil {
			return err
		}
		envIDs := make([]uuid.UUID, len(names))
		for i, n := range names {
			envIDs[i], err = uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err := q.CreateEnvelope(ctx, sqlc.CreateEnvelopeParams{
				ID: envIDs[i], AccountID: acc.ID, UserID: user.ID, Name: n, Color: defaultColor, SortOrder: int32(i + 1), //nolint:gosec // small
			}); err != nil {
				return err
			}
		}
		if req.GetOpeningBalanceMinor() > 0 {
			mc := money.Currency{Code: cur.Code, MinorUnits: int(cur.MinorUnits)}
			if err := writeOpeningDeposit(ctx, q, user.ID, acc.ID, openingOn, req, envIDs, mc); err != nil {
				return err
			}
		}
		view, err = loadAccountView(ctx, q, user.ID, acc, true)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.CreateAccountResponse{Account: view}, nil
}

func validateEnvelopeNames(in []string) ([]string, error) {
	if len(in) > maxOpeningNames {
		return nil, InvalidArgumentf("envelope_names", "must have at most %d names", maxOpeningNames)
	}
	out := make([]string, len(in))
	for i, n := range in {
		v, err := requireText(fmt.Sprintf("envelope_names[%d]", i), n, maxNameLen)
		if err != nil {
			return nil, err
		}
		if j := slices.Index(out[:i], v); j >= 0 {
			return nil, InvalidArgumentf(fmt.Sprintf("envelope_names[%d]", i), "name is used more than once (also at index %d)", j)
		}
		out[i] = v
	}
	return out, nil
}

// checkOpeningBalance validates the opening balance fields that do not need the database.
func checkOpeningBalance(req *piggybankv1.CreateAccountRequest, envelopes int) error {
	bal := req.GetOpeningBalanceMinor()
	if bal < 0 {
		return InvalidArgument("opening_balance_minor", "must not be negative")
	}
	if bal == 0 {
		if len(req.GetOpeningItems()) > 0 {
			return InvalidArgument("opening_items", "needs opening_balance_minor")
		}
		return nil
	}
	if err := checkPositiveAmount("opening_balance_minor", bal); err != nil {
		return err
	}
	if envelopes == 0 {
		return InvalidArgument("opening_balance_minor", "needs at least one envelope in envelope_names")
	}
	items := req.GetOpeningItems()
	if len(items) == 0 && envelopes != 1 {
		return InvalidArgument("opening_items", "is required when there is more than one envelope")
	}
	seen := map[int32]bool{}
	for i, it := range items {
		f := fmt.Sprintf("opening_items[%d]", i)
		if it.GetEnvelopeIndex() < 0 || int(it.GetEnvelopeIndex()) >= envelopes {
			return InvalidArgument(f+".envelope_index", "is outside envelope_names")
		}
		if seen[it.GetEnvelopeIndex()] {
			return InvalidArgument(f+".envelope_index", "envelope is used by more than one item")
		}
		seen[it.GetEnvelopeIndex()] = true
		if err := checkRule(f, openingRule(it)); err != nil {
			return err
		}
	}
	return nil
}

func openingRule(it *piggybankv1.OpeningAllocationItem) itemRule {
	switch r := it.GetRule().(type) {
	case *piggybankv1.OpeningAllocationItem_FixedMinor:
		return itemRule{Fixed: r.FixedMinor, Set: true}
	case *piggybankv1.OpeningAllocationItem_RatioWeight:
		return itemRule{Weight: int64(r.RatioWeight), Set: true}
	}
	return itemRule{}
}

// writeOpeningDeposit writes the opening balance as the first deposit of the new account.
func writeOpeningDeposit(ctx context.Context, q *sqlc.Queries, userID, accountID uuid.UUID, on period.Date, req *piggybankv1.CreateAccountRequest, envIDs []uuid.UUID, cur money.Currency) error {
	var items []allocItem
	if len(req.GetOpeningItems()) == 0 { // one envelope: it gets everything
		items = []allocItem{{EnvelopeID: envIDs[0], Weight: 1}}
	}
	for _, it := range req.GetOpeningItems() {
		r := openingRule(it)
		items = append(items, allocItem{EnvelopeID: envIDs[it.GetEnvelopeIndex()], Fixed: r.Fixed, Weight: r.Weight})
	}
	_, _, err := writeDeposit(ctx, q, userID, accountID, on, req.GetOpeningBalanceMinor(), "", items, cur)
	return err
}

// UpdateAccount changes name, kind, sort order and (without ledger entries) the currency.
func (s *AccountService) UpdateAccount(ctx context.Context, req *piggybankv1.UpdateAccountRequest) (*piggybankv1.UpdateAccountResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	name, err := requireText("name", req.GetName(), maxNameLen)
	if err != nil {
		return nil, err
	}
	kind, err := parseAccountKind("kind", req.GetKind())
	if err != nil {
		return nil, err
	}
	var view *piggybankv1.Account
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		acc, err := q.UpdateAccount(ctx, sqlc.UpdateAccountParams{ID: id, UserID: user.ID, Name: name, Kind: kind, SortOrder: req.GetSortOrder()})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		}
		if isUniqueViolation(err, accountNameKey) {
			return InvalidArgument("name", "an account with this name already exists")
		}
		if err != nil {
			return err
		}
		if code := strings.ToUpper(strings.TrimSpace(req.GetCurrencyCode())); code != "" && code != acc.CurrencyCode {
			if _, err := q.GetCurrency(ctx, code); errors.Is(err, pgx.ErrNoRows) {
				return InvalidArgument("currency_code", "unknown currency")
			} else if err != nil {
				return err
			}
			n, err := q.SetAccountCurrency(ctx, sqlc.SetAccountCurrencyParams{CurrencyCode: code, ID: id, UserID: user.ID})
			if err != nil {
				return err
			}
			if n == 0 {
				return FailedPrecondition("currency cannot change: the account already has ledger entries")
			}
			acc.CurrencyCode = code
		}
		view, err = loadAccountView(ctx, q, user.ID, acc, true)
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.UpdateAccountResponse{Account: view}, nil
}

// ArchiveAccount archives the account and all its envelopes. It fails when an envelope has a
// balance other than 0 or is used by an active recurring expense (rule 7.5).
func (s *AccountService) ArchiveAccount(ctx context.Context, req *piggybankv1.ArchiveAccountRequest) (*piggybankv1.ArchiveAccountResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		acc, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: id, UserID: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		}
		if err != nil {
			return err
		}
		blockers, err := q.ListAccountArchiveBlockers(ctx, sqlc.ListAccountArchiveBlockersParams{ID: id, UserID: user.ID})
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			cur, err := currencyOf(ctx, q, acc.CurrencyCode)
			if err != nil {
				return err
			}
			b := blockers[0]
			return FailedPrecondition(archiveReason(b.EnvelopeName, b.BalanceMinor, b.ActiveRecurring, cur))
		}
		envs, err := q.ListEnvelopesByAccount(ctx, sqlc.ListEnvelopesByAccountParams{AccountID: id, UserID: user.ID})
		if err != nil {
			return err
		}
		for _, e := range envs {
			if _, err := q.SetEnvelopeArchived(ctx, sqlc.SetEnvelopeArchivedParams{Archived: true, ID: e.ID, UserID: user.ID}); err != nil {
				return err
			}
			if err := q.DeletePresetItemsByEnvelope(ctx, sqlc.DeletePresetItemsByEnvelopeParams{EnvelopeID: e.ID, UserID: user.ID}); err != nil {
				return err
			}
		}
		_, err = q.SetAccountArchived(ctx, sqlc.SetAccountArchivedParams{Archived: true, ID: id, UserID: user.ID})
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.ArchiveAccountResponse{}, nil
}

// archiveReason builds the FailedPrecondition text for an envelope that cannot be archived.
func archiveReason(name string, balance, activeRecurring int64, cur money.Currency) string {
	if balance != 0 {
		return fmt.Sprintf("envelope %q has a balance of %s %s: move the money to another envelope first", name, cur.Format(balance), cur.Code)
	}
	return fmt.Sprintf("envelope %q is used by %d active recurring expense(s): change or delete them first", name, activeRecurring)
}

// DeleteAccount deletes an account that has no ledger entries.
func (s *AccountService) DeleteAccount(ctx context.Context, req *piggybankv1.DeleteAccountRequest) (*piggybankv1.DeleteAccountResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: id, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
			return NotFound("account")
		} else if err != nil {
			return err
		}
		has, err := q.AccountHasEntries(ctx, sqlc.AccountHasEntriesParams{ID: id, UserID: user.ID})
		if err != nil {
			return err
		}
		if has {
			return FailedPrecondition("account has ledger entries: archive it instead")
		}
		_, err = q.DeleteAccount(ctx, sqlc.DeleteAccountParams{ID: id, UserID: user.ID})
		if isForeignKeyViolation(err) {
			return FailedPrecondition("account is used by a recurring expense: delete that first")
		}
		return err
	})
	if err != nil {
		return nil, MapError(err)
	}
	return &piggybankv1.DeleteAccountResponse{}, nil
}

// ListActivity returns ledger entries of an account or an envelope, newest first.
func (s *AccountService) ListActivity(ctx context.Context, req *piggybankv1.ListActivityRequest) (*piggybankv1.ListActivityResponse, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	accID, err := optionalUUID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	envID, err := optionalUUID("envelope_id", req.GetEnvelopeId())
	if err != nil {
		return nil, err
	}
	if !accID.Valid && !envID.Valid {
		return nil, InvalidArgument("account_id", "set account_id or envelope_id")
	}
	from, to, err := dateRange("from_on", req.GetFromOn(), "to_on", req.GetToOn())
	if err != nil {
		return nil, err
	}
	size, err := pageSize(req.GetPageSize())
	if err != nil {
		return nil, err
	}
	cur, err := decodePageToken(req.GetPageToken())
	if err != nil {
		return nil, err
	}

	res := &piggybankv1.ListActivityResponse{Entries: []*piggybankv1.ActivityEntry{}}
	err = s.store.InTx(ctx, func(q *sqlc.Queries) error {
		if accID.Valid {
			if _, err := q.GetAccount(ctx, sqlc.GetAccountParams{ID: accID.UUID, UserID: user.ID}); errors.Is(err, pgx.ErrNoRows) {
				return NotFound("account")
			} else if err != nil {
				return err
			}
		}
		if envID.Valid {
			e, err := q.GetEnvelope(ctx, sqlc.GetEnvelopeParams{ID: envID.UUID, UserID: user.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return NotFound("envelope")
			}
			if err != nil {
				return err
			}
			if accID.Valid && e.Envelope.AccountID != accID.UUID {
				return InvalidArgument("envelope_id", "envelope is not in the given account")
			}
		}
		rows, err := q.ListActivity(ctx, sqlc.ListActivityParams{
			UserID: user.ID, AccountID: accID, EnvelopeID: envID, FromDate: from, ToDate: to,
			CursorDate: cur.Date, CursorID: cur.ID, PageSize: size + 1,
		})
		if err != nil {
			return err
		}
		if len(rows) > int(size) {
			rows = rows[:size]
			last := rows[len(rows)-1]
			res.NextPageToken = encodePageToken(last.OccurredOn, last.ID)
		}
		for _, r := range rows {
			res.Entries = append(res.Entries, activityToProto(r))
		}
		return nil
	})
	if err != nil {
		return nil, MapError(err)
	}
	return res, nil
}

func activityToProto(r sqlc.ListActivityRow) *piggybankv1.ActivityEntry {
	e := &piggybankv1.ActivityEntry{
		Id: r.ID.String(), OccurredOn: dateString(r.OccurredOn), EnvelopeId: r.EnvelopeID.String(), AccountId: r.AccountID.String(),
		Amount:      &piggybankv1.Money{AmountMinor: r.AmountMinor, CurrencyCode: r.CurrencyCode},
		Description: r.ExpenseDescription.String, Note: r.Note, CreatedAt: timestamppb.New(r.CreatedAt),
	}
	switch r.Kind {
	case sqlc.EntryKindDeposit:
		e.Kind = piggybankv1.EntryKind_ENTRY_KIND_DEPOSIT
	case sqlc.EntryKindExpense:
		e.Kind = piggybankv1.EntryKind_ENTRY_KIND_EXPENSE
	case sqlc.EntryKindTransfer:
		e.Kind = piggybankv1.EntryKind_ENTRY_KIND_TRANSFER
	case sqlc.EntryKindAdjustment:
		e.Kind = piggybankv1.EntryKind_ENTRY_KIND_ADJUSTMENT
	}
	if r.DepositID.Valid {
		e.DepositId = r.DepositID.UUID.String()
	}
	if r.ExpenseID.Valid {
		e.ExpenseId = r.ExpenseID.UUID.String()
	}
	if r.TransferID.Valid {
		e.TransferId = r.TransferID.UUID.String()
	}
	return e
}
