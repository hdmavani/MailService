"use client";

import React, { createContext, useContext, useState, useEffect } from 'react';
import { MailServiceAPI, Domain } from '@/lib/api';

interface DomainContextType {
    domains: Domain[];
    currentDomain: Domain | null;
    isLoading: boolean;
    refreshDomains: () => Promise<void>;
    setCurrentDomain: (domain: Domain | null) => void;
    // One inbox (address) within the domain, or null for all of them
    currentInbox: string | null;
    setCurrentInbox: (address: string | null) => void;
}

const DomainContext = createContext<DomainContextType | undefined>(undefined);

export function DomainProvider({ children }: { children: React.ReactNode }) {
    const [domains, setDomains] = useState<Domain[]>([]);
    const [currentDomain, setCurrentDomainState] = useState<Domain | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [currentInbox, setCurrentInbox] = useState<string | null>(null);

    // Helper to safely set current domain and persist to localStorage
    const setCurrentDomain = (domain: Domain | null) => {
        setCurrentDomainState(domain);
        setCurrentInbox(null);
        if (typeof window !== 'undefined') {
            if (domain) {
                localStorage.setItem('mail_service_current_domain_id', domain.id);
            } else {
                localStorage.removeItem('mail_service_current_domain_id');
            }
        }
    };

    const refreshDomains = async () => {
        setIsLoading(true);
        try {
            const fetchedDomains = await MailServiceAPI.listDomains();
            setDomains(fetchedDomains);

            // Determine efficient current domain
            if (fetchedDomains.length > 0) {
                // Try to recover from local storage
                const savedId = typeof window !== 'undefined' ? localStorage.getItem('mail_service_current_domain_id') : null;
                const found = savedId ? fetchedDomains.find(d => d.id === savedId) : null;

                if (found) {
                    setCurrentDomainState(found);
                } else {
                    // Default to All (null)
                    setCurrentDomainState(null);
                }
            } else {
                setCurrentDomainState(null);
            }
        } catch (err) {
            console.error("Failed to load domains", err);
        } finally {
            setIsLoading(false);
        }
    };

    useEffect(() => {
        refreshDomains();
    }, []);

    return (
        <DomainContext.Provider value={{ domains, currentDomain, isLoading, refreshDomains, setCurrentDomain, currentInbox, setCurrentInbox }}>
            {children}
        </DomainContext.Provider>
    );
}

export function useDomain() {
    const context = useContext(DomainContext);
    if (context === undefined) {
        throw new Error('useDomain must be used within a DomainProvider');
    }
    return context;
}
