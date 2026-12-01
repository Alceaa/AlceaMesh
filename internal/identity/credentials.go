package identity

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type Credentials struct {
	DeviceID string
	Key      *Key
}

func (c Credentials) SignRequest(request *http.Request, body []byte, now time.Time) error {
	if c.Key == nil {
		return errors.New("identity: no signing key")
	}
	if c.DeviceID == "" {
		return errors.New("identity: no device id")
	}
	return c.Key.SignRequest(request, body, c.DeviceID, now)
}

func (c Credentials) PublicKey() string {
	if c.Key == nil {
		return ""
	}
	return c.Key.PublicKey()
}

type Reason string

const (
	ReasonMalformed         Reason = "malformed"
	ReasonUnknownDevice     Reason = "unknown_device"
	ReasonRevoked           Reason = "revoked"
	ReasonStale             Reason = "stale"
	ReasonReplay            Reason = "replay"
	ReasonBadSignature      Reason = "bad_signature"
	ReasonSignatureRequired Reason = "signature_required"
	ReasonAdminRequired     Reason = "admin_required"
	ReasonRateLimited       Reason = "rate_limited"
	ReasonUnknownInvite     Reason = "unknown_invite"
	ReasonInviteExpired     Reason = "invite_expired"
	ReasonInviteRevoked     Reason = "invite_revoked"
	ReasonInviteExhausted   Reason = "invite_exhausted"
	ReasonUnknownClaim      Reason = "unknown_claim"
	ReasonClaimExpired      Reason = "claim_expired"
	ReasonBadProof          Reason = "bad_proof"
	ReasonBadSignKey        Reason = "bad_sign_key"
	ReasonNotAttachable     Reason = "not_attachable"
	ReasonNotPublic         Reason = "not_public"
)

type RejectedError struct {
	Status int
	Reason Reason
	Detail string
}

func (e *RejectedError) Error() string {
	if e.Reason == "" {
		return e.Detail
	}
	return string(e.Reason) + ": " + e.Detail
}

func ParseRejection(status int, body []byte) *RejectedError {
	var payload struct {
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}
	if payload.Reason == "" && payload.Error == "" {
		return nil
	}
	return &RejectedError{
		Status: status,
		Reason: Reason(payload.Reason),
		Detail: payload.Error,
	}
}

func (e *RejectedError) Matches(reason Reason) bool {
	return e != nil && e.Reason == reason
}

func (r Reason) HumanText() string {
	switch r {
	case ReasonMalformed:
		return "Приложение отправило запрос, который сервер не понял. Обновите приложение и попробуйте снова."
	case ReasonUnknownDevice:
		return "Устройство не зарегистрировано в сети Alcea. Зарегистрируйтесь заново."
	case ReasonRevoked:
		return "Устройство отозвано владельцем сети. Нужна повторная регистрация."
	case ReasonStale:
		return "Проверьте время на компьютере: оно расходится с сервером больше чем на две минуты."
	case ReasonReplay:
		return "Запрос уже был отправлен. Повторите действие."
	case ReasonBadSignature:
		return "Не удалось подтвердить подлинность устройства. Если это повторяется, зарегистрируйтесь заново."
	case ReasonSignatureRequired:
		return "Сеть Alcea требует подписанных запросов. Обновите приложение."
	case ReasonAdminRequired:
		return "Нужен ключ администратора сети — эта операция доступна только владельцу."
	case ReasonRateLimited:
		return "Слишком много попыток подряд. Подождите минуту и повторите."
	case ReasonUnknownInvite:
		return "Такого кода приглашения нет. Проверьте код или возьмите новый у владельца сети."
	case ReasonInviteExpired:
		return "Срок действия кода истёк. Возьмите новый код у владельца сети."
	case ReasonInviteRevoked:
		return "Код отозван владельцем сети. Возьмите новый код."
	case ReasonInviteExhausted:
		return "Этот код уже использован. Возьмите новый код у владельца сети."
	case ReasonUnknownClaim:
		return "Привязка не найдена или устарела. Попробуйте подключиться заново."
	case ReasonClaimExpired:
		return "Время на привязку истекло. Попробуйте подключиться заново."
	case ReasonBadProof:
		return "Не удалось подтвердить, что это ваше устройство. Проверьте, что импортирован правильный файл конфигурации."
	case ReasonBadSignKey:
		return "Сервер не принял ключ устройства. Обновите приложение и попробуйте снова."
	case ReasonNotAttachable:
		return "Это устройство уже привязано или отозвано владельцем сети."
	case ReasonNotPublic:
		return "Сеть Alcea доступна только при включённом VPN. Нажмите «Подключить» и повторите."
	default:
		return ""
	}
}
