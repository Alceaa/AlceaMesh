import type { ReactNode } from "react";
import type { UpdateState } from "../bindings/alceacore.ru/alceamesh";

export type Notify = (kind: "ok" | "error", title: string, message: string) => void;

const phaseLabels: Record<string, string> = {
  manifest: "Проверяю обновление",
  download: "Скачиваю обновление",
  verify: "Проверяю скачанный файл",
  launch: "Запускаю установщик",
};

const phases = ["download", "verify", "launch"];

const phaseTitles: Record<string, string> = {
  download: "Загрузка установщика",
  verify: "Проверка целостности",
  launch: "Запуск установки",
};

function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return "0 МБ";
  }
  const megabytes = bytes / (1024 * 1024);
  if (megabytes >= 1) {
    return `${megabytes.toFixed(1).replace(".", ",")} МБ`;
  }
  return `${Math.max(1, Math.round(bytes / 1024))} КБ`;
}

export function handshakeLabel(seconds: number): string {
  if (seconds < 0) {
    return "Нет ответа от сервера";
  }
  if (seconds < 5) {
    return "только что";
  }
  if (seconds < 60) {
    return `${seconds} с назад`;
  }
  if (seconds < 3600) {
    return `${Math.round(seconds / 60)} мин назад`;
  }
  return `${Math.round(seconds / 3600)} ч назад`;
}

export function formatTraffic(bytes: number): string {
  return formatSize(bytes);
}

export function UpdateProgress({ state }: { state: UpdateState | null }) {
  if (!state || !state.installing) {
    return null;
  }
  const total = state.total;
  const received = Math.min(state.received, total > 0 ? total : state.received);
  const percent = total > 0 ? Math.min(100, Math.round((received / total) * 100)) : 0;
  const current = phases.indexOf(state.phase);

  return (
    <div className="update-progress">
      <div className="progress" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
        <div
          className="progress-bar"
          style={{ width: total > 0 ? `${percent}%` : "100%" }}
          data-done={state.phase === "launch" ? "1" : "0"}
        />
      </div>
      <div className="row">
        <span className="label">{phaseLabels[state.phase] ?? "Готовлюсь"}</span>
        <span className="value mono">
          {total > 0 ? `${formatSize(received)} из ${formatSize(total)} · ${percent}%` : formatSize(received)}
        </span>
      </div>
      <ol className="stages">
        {phases.map((phase, index) => (
          <li
            key={phase}
            className={index < current ? "is-done" : index === current ? "is-current" : ""}
          >
            {phaseTitles[phase]}
          </li>
        ))}
      </ol>
    </div>
  );
}

export function Pill({ label, on }: { label: string; on: boolean }) {
  return (
    <span className={on ? "pill is-on" : "pill is-off"}>
      <span className="dot" />
      {label}
    </span>
  );
}

export function StatusBadge({ online }: { online: boolean }) {
  return (
    <span className={online ? "badge is-on" : "badge is-off"}>
      {online ? "Онлайн" : "Офлайн"}
    </span>
  );
}

export function Card({ children }: { children: ReactNode }) {
  return <div className="card">{children}</div>;
}

export function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="section">
      <div className="section-head">
        <h2>{title}</h2>
        <span className="spacer" />
        {action}
      </div>
      {children}
    </section>
  );
}

export function Switch({
  checked,
  disabled,
  onToggle,
}: {
  checked: boolean;
  disabled?: boolean;
  onToggle: (next: boolean) => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      className={checked ? "switch is-on" : "switch"}
      onClick={() => onToggle(!checked)}
    />
  );
}
