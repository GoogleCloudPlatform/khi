/**
 * Copyright 2026 Google LLC
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import { ComponentFixture, TestBed } from '@angular/core/testing';
import { HorizontalScrollCalculator } from 'src/app/timeline/components/calculator/horizontal-scroll-calculator';
import { TimelineHorizontalScrollbarComponent } from 'src/app/timeline/components/timeline-horizontal-scrollbar.component';

describe('TimelineHorizontalScrollbarComponent', () => {
  let fixture: ComponentFixture<TimelineHorizontalScrollbarComponent>;
  let component: TimelineHorizontalScrollbarComponent;

  const calculator = new HorizontalScrollCalculator(1000n, 3000n, 0);

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [TimelineHorizontalScrollbarComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(TimelineHorizontalScrollbarComponent);
    component = fixture.componentInstance;

    // 2000ns span at 1px/ns with 500px viewport => scrollable range [1000n, 2500n], thumbWidth = 25% of 500px = 125px, maxThumbTravel = 375px, thumbLeft = 187.5px.
    const metrics = calculator.scrollbarMetrics(1750n, 1, 500, 500);
    fixture.componentRef.setInput('calculator', calculator);
    fixture.componentRef.setInput('metrics', metrics);
    fixture.componentRef.setInput('pixelsPerNs', 1);
    fixture.componentRef.setInput('viewportWidth', 500);
    fixture.detectChanges();
  });

  // Renders thumb width, offset, and ARIA scrollbar value matching the midpoint of the scrollable span.
  it('renders thumb geometry and ARIA attributes from scrollbar metrics', () => {
    const track = fixture.nativeElement.querySelector('.track') as HTMLElement;
    const thumb = fixture.nativeElement.querySelector('.thumb') as HTMLElement;

    expect(track.getAttribute('role')).toBe('scrollbar');
    expect(track.getAttribute('aria-orientation')).toBe('horizontal');
    expect(track.getAttribute('aria-valuemin')).toBe('0');
    expect(track.getAttribute('aria-valuemax')).toBe('100');
    expect(track.getAttribute('aria-valuenow')).toBe('50');
    expect(thumb.style.getPropertyValue('--thumb-width')).toBe('125px');
    expect(thumb.style.getPropertyValue('--thumb-left')).toBe('187.5px');
  });

  // Emits updated viewportLeftTimeNs while dragging the thumb and clears dragging state on pointerup.
  it('emits viewportLeftTimeNsChange on thumb pointer drag', () => {
    const thumb = fixture.nativeElement.querySelector('.thumb') as HTMLElement;

    const emitted: bigint[] = [];
    component.viewportLeftTimeNsChange.subscribe((val) => emitted.push(val));

    thumb.dispatchEvent(
      new PointerEvent('pointerdown', {
        button: 0,
        clientX: 300,
        bubbles: true,
        cancelable: true,
      }),
    );
    fixture.detectChanges();

    expect(thumb.classList.contains('is-dragging')).toBeTrue();

    // Drag right by +100px (thumbLeft=287.5 of 375 travel -> 1000 + 1150 = 2150n), then +200px to clamp at maxViewportLeftTimeNs (2500n).
    window.dispatchEvent(
      new PointerEvent('pointermove', {
        clientX: 400,
      }),
    );
    window.dispatchEvent(
      new PointerEvent('pointermove', {
        clientX: 500,
      }),
    );
    fixture.detectChanges();

    window.dispatchEvent(new PointerEvent('pointerup', { clientX: 500 }));
    fixture.detectChanges();

    expect(emitted).toEqual([2150n, 2500n]);
    expect(thumb.classList.contains('is-dragging')).toBeFalse();
  });

  // Centers the thumb at the clicked track coordinate and emits the corresponding timestamp.
  it('jumps and centers thumb on track click outside the thumb', () => {
    const track = fixture.nativeElement.querySelector('.track') as HTMLElement;
    spyOn(track, 'getBoundingClientRect').and.returnValue({
      left: 100,
      top: 0,
      width: 500,
      height: 14,
    } as DOMRect);

    const emitted: bigint[] = [];
    component.viewportLeftTimeNsChange.subscribe((val) => emitted.push(val));

    // Clicking at clientX=275 => clickX=175, centered thumbLeft = 175 - 62.5 = 112.5 (30% of 375 travel => 1000 + 450 = 1450n).
    track.dispatchEvent(
      new PointerEvent('pointerdown', {
        button: 0,
        clientX: 275,
        bubbles: true,
        cancelable: true,
      }),
    );

    expect(emitted).toEqual([1450n]);
  });

  // Stops mousedown propagation so clicking the scrollbar does not trigger parent chart drag-to-pan.
  it('stops mousedown event propagation on track and thumb', () => {
    const track = fixture.nativeElement.querySelector('.track') as HTMLElement;
    const thumb = fixture.nativeElement.querySelector('.thumb') as HTMLElement;
    const parentSpy = jasmine.createSpy('parentMouseDown');
    fixture.nativeElement.addEventListener('mousedown', parentSpy);

    track.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    thumb.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));

    expect(parentSpy).not.toHaveBeenCalled();
  });

  // Removes window pointer listeners when the component is destroyed mid-drag.
  it('cleans up window pointer listeners if destroyed during drag', () => {
    const thumb = fixture.nativeElement.querySelector('.thumb') as HTMLElement;

    const emitted: bigint[] = [];
    component.viewportLeftTimeNsChange.subscribe((val) => emitted.push(val));

    thumb.dispatchEvent(
      new PointerEvent('pointerdown', {
        button: 0,
        clientX: 200,
        bubbles: true,
        cancelable: true,
      }),
    );
    fixture.destroy();

    window.dispatchEvent(new PointerEvent('pointermove', { clientX: 350 }));

    expect(emitted).toEqual([]);
  });
});
