package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@AllArgsConstructor
@NoArgsConstructor
@Data
@Builder
public class MSong {
    private String id;
    private String title;
    private String artist;
    private String url;
    private Long downloaded_at;
}
