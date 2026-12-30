import { apiJson } from './client';
import type { components } from '../types/generated/api';

export type PhoneReview = components['schemas']['PhoneReview'];
export type PhoneDecision = components['schemas']['PhoneReviewDecision'];
export type PhoneAcceptance = components['schemas']['PhoneReviewAcceptance'];

export const getPhoneReviews = () => apiJson<PhoneReview[]>('/contacts/phone-reviews');

const decide = (action: 'accept' | 'reject', body: PhoneDecision) =>
  apiJson(`/contacts/phone-reviews/${action}`, { method: 'POST', body: JSON.stringify(body) });

export const acceptPhoneReview = (body: PhoneAcceptance) => decide('accept', body);
export const rejectPhoneReview = (body: PhoneDecision) => decide('reject', body);
