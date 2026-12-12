// A line of the engine's, where one is shown as it is, as a sentence: the
// engine writes its lines in lower case, the way a log does. What a job
// says while it runs is the Go side's, see lineOf in
// cmd/framefairy-app/cards.go.
export function sentence(text: string): string {
  const said = text.trim();
  return said ? said[0].toUpperCase() + said.slice(1) : "";
}
