export function Message(props: { title: string; text?: string; children?: React.ReactNode }) {
  return (
    <main className="card" aria-live="polite">
      <h1>{props.title}</h1>
      {props.text && <p>{props.text}</p>}
      {props.children && <div className="actions">{props.children}</div>}
    </main>
  );
}
