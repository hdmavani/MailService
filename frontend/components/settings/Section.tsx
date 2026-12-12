// One part of a settings page: what it is on the left, its controls on the
// right. Hairlines separate sections instead of boxing each one as a card.
export function Section({ title, description, aside, children }: {
    title: string;
    description?: React.ReactNode;
    aside?: React.ReactNode;
    children: React.ReactNode;
}) {
    return (
        <section className="grid gap-x-12 gap-y-5 border-t py-8 first:border-t-0 first:pt-2 md:grid-cols-[220px_minmax(0,1fr)]">
            <div>
                <h2 className="text-sm font-medium">{title}</h2>
                {description && <p className="mt-1 text-[13px] leading-5 text-muted-foreground">{description}</p>}
                {aside}
            </div>
            <div className="space-y-5">{children}</div>
        </section>
    );
}
