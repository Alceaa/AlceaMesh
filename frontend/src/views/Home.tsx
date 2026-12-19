import { useEffect, useRef, useState } from "react";
import { mesh, messageOf } from "../api";
import type { ConnectionStatus, NetworkTransport, NetworkView, ServiceState, UpdateState } from "../api";
import { Card, Switch, UpdateProgress, formatTraffic, handshakeLabel } from "../components";
import type { Notify } from "../components";

type Props = {
  status: ConnectionStatus | null;
  network: NetworkView | null;
  transport: NetworkTransport | null;
  update: UpdateState | null;
  busy: boolean;
  onRefresh: (quiet?: boolean) => Promise<void> | void;
  onUpdateStarted: () => void;
  onNotify: Notify;
  onGoSettings: () => void;
};

export default function HomeView({
  status,
  network,
  transport,
  update,
  busy,
  onRefresh,
  onUpdateStarted,
  onNotify,
  onGoSettings,
}: Props) {
  const [pending, setPending] = useState(false);
  const [service, setService] = useState<ServiceState | null>(null);
  const [available, setAvailable] = useState<UpdateState | null>(null);
  const [dismissed, setDismissed] = useState("");
  const [starting, setStarting] = useState(false);
  const [invite, setInvite] = useState("");
  const [joining, setJoining] = useState(false);
  const autoStarted = useRef("");

  const installing = update?.installing ?? false;

  const configured = status?.configured ?? false;
  const running = status?.running ?? false;
  const serviceUp = status?.serviceUp ?? false;
  const accept = network?.identity.accept ?? false;
  const direct = transport?.direct ?? false;
  const connectionLabel = !running ? "—" : direct ? "Прямое" : "Через сервер";

  const startService = async (asAdmin: boolean) => {
    try {
      const result = await mesh.startService(asAdmin);
      setService(result);
      await onRefresh(true);
    } catch (error) {
      onNotify("error", "VPN", messageOf(error));
    }
  };

  const startInstall = async () => {
    setStarting(true);
    try {
      const message = await mesh.installUpdate();
      onUpdateStarted();
      onNotify("ok", "Обновление", message);
    } catch (error) {
      onNotify("error", "Обновление", messageOf(error));
    } finally {
      setStarting(false);
    }
  };

  useEffect(() => {
    if (!available?.available || !available.auto || installing) return;
    if (autoStarted.current === available.latest) return;
    autoStarted.current = available.latest;
    void startInstall();
  }, [available, installing]);

  useEffect(() => {
    if (serviceUp) {
      setService(null);
      return;
    }
    let cancelled = false;
    void (async () => {
      try {
        const result = await mesh.startService(false);
        if (!cancelled) setService(result);
      } catch {
        if (!cancelled) setService(null);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [serviceUp]);

  useEffect(() => {
    let cancelled = false;
    const check = async () => {
      try {
        const state = await mesh.updateCheck();
        if (cancelled) return;
        setAvailable(state.available ? state : null);
      } catch {
        if (!cancelled) setAvailable(null);
      }
    };
    const timer = window.setTimeout(() => void check(), 15000);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, []);

  const toggleConnection = async () => {
    setPending(true);
    try {
      if (running) {
        await mesh.disconnect();
        onNotify("ok", "VPN", "Соединение разорвано");
      } else {
        await mesh.connect();
        onNotify("ok", "VPN", "Соединение установлено");
      }
      await onRefresh(false);
    } catch (error) {
      onNotify("error", "VPN", messageOf(error));
    } finally {
      setPending(false);
    }
  };

  const toggleAccept = async (next: boolean) => {
    try {
      await mesh.setAccept(next);
      await onRefresh(true);
    } catch (error) {
      onNotify("error", "Доступ", messageOf(error));
    }
  };

  const joinNetwork = async () => {
    const code = invite.trim();
    if (code === "") {
      onNotify("error", "Соединение", "Введите код приглашения");
      return;
    }
    setJoining(true);
    try {
      const text = await mesh.joinWithInvite(code);
      setInvite("");
      onNotify("ok", "Соединение", text);
      await onRefresh(false);
    } catch (error) {
      onNotify("error", "Соединение", messageOf(error));
    } finally {
      setJoining(false);
    }
  };

  const importConfig = async () => {
    try {
      const summary = await mesh.importConfig();
      if (summary?.name) {
        onNotify("ok", "Конфигурация", "Импортировано: " + summary.name);
      }
      await onRefresh(false);
    } catch (error) {
      onNotify("error", "Конфигурация", messageOf(error));
    }
  };

  return (
    <>
      {installing ? (
        <section className="section">
          <div className="section-head">
            <h2>Обновление</h2>
            <span className="spacer" />
            <span className="badge is-on">{update?.latest || "—"}</span>
          </div>
          <Card>
            <UpdateProgress state={update} />
            <div className="hint">
              Приложение закроется и откроется заново само — ждать не нужно.
            </div>
          </Card>
        </section>
      ) : available && available.available && available.latest !== dismissed ? (
        <section className="section">
          <div className="section-head">
            <h2>Доступно обновление</h2>
            <span className="spacer" />
            <span className="badge is-on">{available.latest}</span>
          </div>
          <Card>
            <div className="card-body">
              <div className="row">
                <span className="label">Установлено</span>
                <span className="value mono">{available.current}</span>
              </div>
              {available.notes ? (
                <div className="row">
                  <span className="label">Что нового</span>
                  <span className="value">{available.notes}</span>
                </div>
              ) : null}
            </div>
            <div className="card-foot">
              <button className="btn btn-primary" disabled={starting} onClick={() => void startInstall()}>
                Обновить сейчас
              </button>
              <button className="btn" disabled={starting} onClick={() => setDismissed(available.latest)}>
                Позже
              </button>
            </div>
          </Card>
        </section>
      ) : null}

      {update?.error ? (
        <section className="section">
          <div className="error">{update.error}</div>
        </section>
      ) : null}

      <section className="section">
        <div className="section-head">
          <h2>Подключение VPN</h2>
          <span className="spacer" />
          <span className={running ? "badge is-on" : "badge is-off"}>
            {running ? "Активно" : "Неактивно"}
          </span>
        </div>

        {configured ? (
          <Card>
            <div className="card-body">
              <div className="row">
                <span className="label">Сеть</span>
                <span className="value">{status?.network || "—"}</span>
              </div>
              <div className="row">
                <span className="label">VPN-адрес</span>
                <span className="value mono">{status?.address || "—"}</span>
              </div>
              <div className="row">
                <span className="label">Соединение</span>
                <span className="value">{connectionLabel}</span>
              </div>
              {running && status?.hasStats ? (
                <>
                  <div className="row">
                    <span className="label">Связь с сервером</span>
                    <span className="value">{handshakeLabel(status?.handshakeAge ?? 0)}</span>
                  </div>
                  <div className="row">
                    <span className="label">Трафик</span>
                    <span className="value mono">
                      {formatTraffic(status?.rxBytes ?? 0)} получено · {formatTraffic(status?.txBytes ?? 0)} отправлено
                    </span>
                  </div>
                </>
              ) : null}
            </div>
            {running && status?.serverRouteNeeded && (status?.serverRoutes ?? []).length === 0 ? (
              <div className="error">
                Маршрут к серверу вне туннеля не добавлен: туннель поднят, но данные не пойдут. Обновите приложение
                или напишите нам — это ошибка сети, а не вашего конфигурационного файла.
              </div>
            ) : null}
            <div className="card-foot">
              <button
                className={running ? "btn" : "btn btn-primary"}
                disabled={pending || busy || !status?.serviceUp}
                onClick={() => void toggleConnection()}
              >
                {running ? "Отключить" : "Подключить"}
              </button>
            </div>
          </Card>
        ) : (
          <Card>
            <div className="card-body">
              <div className="field">
                <label>Код приглашения</label>
                <input
                  value={invite}
                  onChange={(event) => setInvite(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") void joinNetwork();
                  }}
                  placeholder="Введите полученный код"
                />
              </div>
              {running ? (
                <div className="error">
                  Туннель ещё поднят, хотя конфигурации нет. Отключите его — иначе в системе останутся маршруты.
                </div>
              ) : null}
            </div>
            <div className="card-foot">
              <button
                className="btn btn-primary"
                disabled={joining || busy || invite.trim() === ""}
                onClick={() => void joinNetwork()}
              >
                {joining ? "Подключаюсь…" : "Подключиться по коду"}
              </button>
              {running ? (
                <button className="btn" disabled={pending || busy} onClick={() => void toggleConnection()}>
                  Отключить
                </button>
              ) : null}
              <button className="btn" disabled={busy} onClick={() => void importConfig()}>
                Импортировать .conf
              </button>
              <button className="btn" onClick={onGoSettings}>
                Настройки
              </button>
            </div>
          </Card>
        )}

        {status && !status.serviceUp && (
          <div className="error">
            <div>
              {service?.message ||
                "VPN недоступен: служба AlceaMesh не отвечает. Перезапустите приложение или запустите службу от имени администратора."}
            </div>
            {service?.needsRights ? (
              <div className="row" style={{ marginTop: 10 }}>
                <button className="btn" onClick={() => void startService(true)}>
                  Запустить службу с правами администратора
                </button>
              </div>
            ) : null}
            {service && !service.installed ? (
              <div className="row" style={{ marginTop: 10 }}>
                <button className="btn" onClick={() => void startService(false)}>
                  Проверить службу ещё раз
                </button>
              </div>
            ) : null}
          </div>
        )}

        {status?.serviceOutdated ? (
          <div className="error">
            Служба AlceaMesh обновлена не полностью: работает версия {status.serviceVersion}. Закройте приложение и
            запустите установщик ещё раз — он обновит и службу, и приложение.
          </div>
        ) : null}
      </section>

      <section className="section">
        <div className="section-head">
          <h2>Обмен</h2>
        </div>
        <Card>
          <div className="switch-row">
            <div className="text">
              <span className="title">Принимать файлы</span>
              <span className="hint">Другие увидят вас в списке</span>
            </div>
            <Switch
              checked={accept}
              disabled={!configured || busy}
              onToggle={(next) => void toggleAccept(next)}
            />
          </div>
        </Card>
      </section>
    </>
  );
}
